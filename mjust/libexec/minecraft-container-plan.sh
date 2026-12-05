#!/usr/bin/bash
# Capture systemd and container evidence without asking the game to be ready.
jv_container_runtime() {
    local properties name key value load='' sub='' job=unknown status=absent
    active=''; running=''; container_id=''
    plan_error='Runtime state could not be inspected.'
    properties="$(systemctl show --all --property=LoadState,ActiveState,SubState,Job -- "${JV_INSTANCE_UNIT}")" || return 1
    while IFS='=' read -r key value; do
        case "${key}" in
            LoadState) load="${value}";;
            ActiveState) active="${value}";;
            SubState) sub="${value}";;
            Job) job="${value}";;
        esac
    done <<< "${properties}"
    plan_error='Runtime is changing or has a queued systemd job.'
    [[ ${load} == loaded && -n ${sub} && ( -z ${job} || ${job} == 0 ) && ${sub} != *auto-restart* ]] || return 1
    case "${active}" in active|inactive|failed) ;; *) return 1 ;; esac
    plan_error='Container state could not be inspected.'
    name="$(podman ps --all --filter "name=^${JV_INSTANCE_CONTAINER}$" --format '{{.Names}}')" || return 1
    if [[ -n ${name} ]]; then
        [[ ${name} == "${JV_INSTANCE_CONTAINER}" ]] || return 1
        status="$(podman inspect "${name}" --format '{{.State.Status}}')" || return 1
    fi
    if [[ ${active} == active ]]; then
        plan_error='Runtime is changing or the service has no running container.'
        [[ ${status} == running ]] || return 1
        plan_error='Container identity could not be inspected.'
        container_id="$(podman inspect "${name}" --format '{{.Id}}')" || return 1
        running="$(podman inspect "${name}" --format '{{.Image}}')" || return 1
        [[ -n ${container_id} && -n ${running} ]] || return 1
    else
        plan_error='Stopped state could not be verified. A live or transitioning container may remain.'
        case "${status}" in absent|exited|stopped|created) ;; *) return 1 ;; esac
    fi
    plan_error='Runtime state could not be recorded.'
    runtime="$(jq -cn --arg active "${active}" --arg sub "${sub}" --arg container_status "${status}" \
        '{active:$active,sub:$sub,container_status:$container_status}')" || return 1
}

# A missing local image is a valid plan state. Other Podman failures retain
# their diagnostic category instead of being treated as a cache miss.
jv_container_local_image() {
    local ref="$1" rc
    planned_image_id=''; planned_image_digest=''
    if podman image exists "${ref}"; then
        planned_image_id="$(podman image inspect "${ref}" --format '{{.Id}}')" || return 1
        planned_image_digest="$(podman image inspect "${ref}" --format '{{.Digest}}')" || return 1
        [[ -n ${planned_image_id} && ${planned_image_digest} =~ ^sha256:[a-f0-9]{64}$ ]]
    else
        rc=$?
        [[ ${rc} == 1 ]]
    fi
}

# Image-only planning. Caller has loaded and verified the exact instance record.
jv_container_plan() {
    local configured_id configured_digest target_id target_digest record_hash state
    image="${JV_MINECRAFT_IMAGE_REPO}:${MINECRAFT_IMAGE_TAG}"
    remote=""
    plan_error='Registry channel could not be verified.'
    if [[ ${1:-} != local ]]; then
        remote="$(jv_remote_platform_digest "${image}")" || return 1
        [[ ${remote} =~ ^sha256:[a-f0-9]{64}$ ]] || return 1
    fi
    target="${JV_MINECRAFT_IMAGE_REPO}@${remote}"
    jv_container_runtime || return 1
    plan_error='Local image identity could not be verified.'
    jv_container_local_image "${JV_INSTANCE_IMAGE_REF}" || return 1
    configured_id="${planned_image_id}"; configured_digest="${planned_image_digest}"
    target_id=""; target_digest=""
    if [[ ${1:-} != local ]]; then
        plan_error='Downloaded image inspection failed.'
        jv_container_local_image "${target}" || return 1
        target_id="${planned_image_id}"; target_digest="${planned_image_digest}"
        plan_error='Downloaded image identity does not match the reviewed target.'
        [[ -z ${target_id} || ${target_digest} == "${remote}" ]] || return 1
    fi
    if [[ -z ${configured_id} ]]; then state=image_missing
    elif [[ ${configured_digest} != "${remote}" ]]; then state=update_available
    elif [[ -z ${target_id} ]]; then state=image_missing
    elif [[ ${active} == active && ${running} != "${target_id}" ]]; then state=restart_needed
    else state=up_to_date; fi
    plan_error='Committed instance configuration could not be verified.'
    record_hash="$(sha256sum "/etc/justvoxel/instances/${JV_INSTANCE_ID}/config.json")" || return 1
    plan="$(jq -cn --arg id "${JV_INSTANCE_ID}" --arg image "${image}" --arg remote "${remote}" \
        --arg configured "${JV_INSTANCE_IMAGE_REF}" --arg local_id "${configured_id}" --arg local_digest "${configured_digest}" \
        --arg target_id "${target_id}" --arg running "${running}" --arg container_id "${container_id}" --argjson runtime "${runtime}" --arg record "${record_hash}" \
        '{id:$id,image:$image,remote:$remote,configured:$configured,local_id:$local_id,local_digest:$local_digest,target_id:$target_id,running:$running,container_id:$container_id,runtime:$runtime,record:$record}')" || return 1
    plan_error='The container update plan could not be recorded.'
    fingerprint="sha256:$(printf '%s' "${plan}" | sha256sum | cut -d' ' -f1)" || return 1
    container_state="${state}"
    container_running=false
    [[ ${active} != active ]] || container_running=true
}
