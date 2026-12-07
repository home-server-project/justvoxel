package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Execute the production fixed helper in an isolated command fixture. All runtime
// and network boundaries are stubs; instance-context and the planner are real.
type containerFixture struct {
	t                         *testing.T
	root, helper, remote, old string
	repository, channel       string
}

func newContainerFixture(t *testing.T) *containerFixture {
	t.Helper()
	return newContainerImageFixture(t, "docker.io/itzg/minecraft-server", "stable", "paper", "26.2", true)
}

func newContainerImageFixture(t *testing.T, repository, channel, software, version string, pinned bool) *containerFixture {
	t.Helper()
	f := &containerFixture{t: t, root: t.TempDir(), remote: "sha256:" + strings.Repeat("2", 64), old: "sha256:" + strings.Repeat("1", 64), repository: repository, channel: channel}
	f.helper = filepath.Join(f.root, "minecraft-container-update")
	for _, name := range []string{"instances/jv-a1b2c3", "instances/jv-sibling", "bin"} {
		if err := os.MkdirAll(filepath.Join(f.root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.write("active", "active")
	f.write("running", "old-id")
	f.write("players", "There are 0 of a max of 20 players online:")
	f.write("architecture", "x86_64")
	f.write("remote", f.remote)
	f.write("calls", "")
	imageDigest := ""
	if pinned {
		imageDigest = f.old
	}
	policy, crossplay := "recommended", "true"
	if software == "bedrock" {
		policy, crossplay = "pinned", "false"
	}
	record := `{"schema_version":1,"runtime":{"id":"jv-a1b2c3","software":"` + software + `","image_tag":"` + channel + `","image_digest":"` + imageDigest + `","version":"` + version + `","version_policy":"` + policy + `","uid":1000,"gid":1000,"bedrock_enabled":` + crossplay + `},"storage":{"root":"/fixture","data_path":"/fixture/minecraft-instances/jv-a1b2c3/data"}}`
	if software == "bedrock" {
		record = strings.Replace(record, `"uid":1000,"gid":1000`, `"uid":1234,"gid":2345`, 1)
	}
	f.write("instances/jv-a1b2c3/config.json", record)
	f.write("instances/jv-sibling/config.json", "sibling must remain identical")
	common := `sleep(){
 if [[ -f $FIXTURE_ROOT/stopping ]]; then
  printf inactive > "$FIXTURE_ROOT/active"
  printf '' > "$FIXTURE_ROOT/running"
  rm "$FIXTURE_ROOT/stopping"
 fi
}
require_root(){ :; }
validate_server_capabilities(){ :; }
JV_MINECRAFT_IMAGE_REPO=docker.io/itzg/minecraft-server
JV_MAINTENANCE_LOCK="$FIXTURE_ROOT/lock"
JV_SETUP_IN_PROGRESS="$FIXTURE_ROOT/setup"
flock(){
 command flock "$@" || return $?
 printf 'flock %s\n' "$*" >> "$FIXTURE_ROOT/calls"
}
uname(){
 if [[ $* == -m && -f $FIXTURE_ROOT/architecture ]]; then
  cat "$FIXTURE_ROOT/architecture"
 else
  command uname "$@"
 fi
}
systemctl(){
 printf 'systemctl %s\n' "$*" >> "$FIXTURE_ROOT/calls"
 case "$1" in
 show)
  active=$(cat "$FIXTURE_ROOT/active")
  if [[ $2 == --all ]]; then
   case "$active" in
    active) sub=running; job=;;
    activating) sub=auto-restart; job=23;;
    failed) sub=failed; job=;;
    *) sub=dead; job=;;
   esac
   printf 'LoadState=loaded\nActiveState=%s\nSubState=%s\nJob=%s\n' "$active" "$sub" "$job"
  else cat "$FIXTURE_ROOT/active"; fi;;
 is-active) [[ $(cat "$FIXTURE_ROOT/active") == active ]];;
 --no-block)
  [[ $# == 3 && $2 == stop && $3 == minecraft-jv-a1b2c3.service ]] || return 93
  [[ ! -f $FIXTURE_ROOT/stop-fail ]] || return 18
  printf deactivating > "$FIXTURE_ROOT/active"
  touch "$FIXTURE_ROOT/stopping";;
 stop)
  [[ $# == 2 && $2 == minecraft-jv-a1b2c3.service ]] || return 93
  printf inactive > "$FIXTURE_ROOT/active"
  printf '' > "$FIXTURE_ROOT/running";;
 start)
  [[ $# == 2 && $2 == minecraft-jv-a1b2c3.service ]] || return 93
  [[ $(cat "$FIXTURE_ROOT/active") != active ]] || return 0
  # Model ExecStartPre opening the same lock independently of updater fd 9.
  if ! command flock -n "$JV_MAINTENANCE_LOCK" true; then
   printf 'crossplay lock blocked\n' >> "$FIXTURE_ROOT/calls"
   return 98
  fi
  printf 'crossplay lock acquired\n' >> "$FIXTURE_ROOT/calls"
  if [[ $FIXTURE_REPOSITORY == */minecraft-bedrock-server && -f $FIXTURE_ROOT/legacy-booleans ]]; then
   [[ $(cat "$FIXTURE_ROOT/active") == inactive && ! -s $FIXTURE_ROOT/running ]] || return 99
   printf 'Bedrock ExecStartPre repair\n' >> "$FIXTURE_ROOT/calls"
   rm "$FIXTURE_ROOT/legacy-booleans"
  fi
  if [[ -f $FIXTURE_ROOT/start-fail ]]; then rm "$FIXTURE_ROOT/start-fail"; return 19; fi
  printf active > "$FIXTURE_ROOT/active"
  if [[ $(jq -r .runtime.image_digest "$FIXTURE_ROOT/instances/jv-a1b2c3/config.json") == "$FIXTURE_REMOTE" ]];then if [[ -f $FIXTURE_ROOT/wrong-new-id ]]; then printf wrong-id > "$FIXTURE_ROOT/running"; else printf new-id > "$FIXTURE_ROOT/running"; fi;else printf old-id > "$FIXTURE_ROOT/running";fi;;
 *) return 93;;esac
}
skopeo(){
 printf 'skopeo %s\n' "$*" >> "$FIXTURE_ROOT/calls"
 [[ $1 == inspect && ${*: -1} == "docker://$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL" ]] || return 94
 [[ ! -f $FIXTURE_ROOT/registry-fail ]] || return 18
 case "$2" in
 --raw) if [[ -f $FIXTURE_ROOT/manifest ]]; then cat "$FIXTURE_ROOT/manifest"; else printf '{}'; fi ;;
 --format) [[ $3 == '{{.Digest}}' ]] && cat "$FIXTURE_ROOT/remote" ;;
 *) return 94 ;;
 esac
}
podman(){
 printf 'podman %s\n' "$*" >> "$FIXTURE_ROOT/calls"
 case "$1" in
 pull)
  [[ $# == 2 && $2 == "$FIXTURE_REPOSITORY@$FIXTURE_REMOTE" ]] || return 94
  [[ ! -f $FIXTURE_ROOT/pull-fail ]] || return 17
  printf 'Copying blob fixture\nCopying config fixture\nWriting manifest fixture\n'
  touch "$FIXTURE_ROOT/downloaded"
  if [[ -f $FIXTURE_ROOT/move-remote ]]; then cat "$FIXTURE_ROOT/move-remote" > "$FIXTURE_ROOT/remote"; fi
  if [[ -f $FIXTURE_ROOT/restart-during-pull ]]; then
   printf activating > "$FIXTURE_ROOT/active"
   printf '' > "$FIXTURE_ROOT/running"
  fi;;
 ps) [[ $(cat "$FIXTURE_ROOT/active") != active ]] || printf minecraft-jv-a1b2c3;;
 image)
  if [[ $2 == exists ]]; then
   [[ $# == 3 ]] || return 94
   case "$3" in
   "$FIXTURE_REPOSITORY@$FIXTURE_REMOTE")
    [[ ! -f $FIXTURE_ROOT/exists-fail ]] || return 125
    [[ -f $FIXTURE_ROOT/downloaded ]]; return $? ;;
   "$FIXTURE_REPOSITORY@$FIXTURE_OLD"|"$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL") [[ ! -f $FIXTURE_ROOT/missing ]]; return $? ;;
   *) return 94 ;;
   esac
  fi
  [[ $# == 5 && $2 == inspect && $4 == --format ]] || return 94
  if [[ $3 == "$FIXTURE_REPOSITORY@$FIXTURE_REMOTE" || $3 == new-id ]];then
   [[ -f $FIXTURE_ROOT/downloaded ]] || return 1
   [[ ! -f $FIXTURE_ROOT/inspect-fail ]] || return 125
   case "$5" in
   '{{.Digest}}')
    if [[ -f $FIXTURE_ROOT/digest-mismatch ]]; then printf '%s' "$FIXTURE_OLD"; else printf '%s' "$FIXTURE_REMOTE"; fi ;;
   '{{.Os}}/{{.Architecture}}')
    if [[ -f $FIXTURE_ROOT/image-platform ]]; then cat "$FIXTURE_ROOT/image-platform"; else printf 'linux/amd64'; fi ;;
   '{{.Id}}') printf new-id ;;
   *) return 94 ;;
   esac
  else
   [[ $3 == old-id || $3 == "$FIXTURE_REPOSITORY@$FIXTURE_OLD" || $3 == "$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL" ]] || return 94
   [[ ! -f $FIXTURE_ROOT/missing ]] || return 1
   if [[ $3 == "$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL" && -f $FIXTURE_ROOT/current-tag ]]; then
    if [[ $5 == *Digest* ]];then printf '%s' "$FIXTURE_REMOTE";else printf new-id;fi
   elif [[ $5 == *Digest* ]];then printf '%s' "$FIXTURE_OLD";else printf old-id;fi
  fi;;
 inspect)
  if [[ $2 == --type && $3 == container && $4 == --format ]]; then format=$5; container=$6
  elif [[ $2 == --format ]]; then format=$3; container=$4; else container=$2; [[ $3 == --format ]] || return 94; format=$4; fi
  [[ $container == minecraft-jv-a1b2c3 ]] || return 94
  case "$format" in
   '{{.State.Running}}') [[ -n $(cat "$FIXTURE_ROOT/running") ]] && printf true || printf false;;
   '{{.State.Status}}') [[ -n $(cat "$FIXTURE_ROOT/running") ]] && printf running || printf exited;;
   '{{.Image}}') [[ -n $(cat "$FIXTURE_ROOT/running") ]] || return 1; cat "$FIXTURE_ROOT/running";;
   '{{.Id}}') printf fixture-container-id;;
   *) return 94;;esac;;
 exec)
  [[ -n $(cat "$FIXTURE_ROOT/running") ]] || return 1
  if [[ $FIXTURE_REPOSITORY == */minecraft-bedrock-server ]]; then
   [[ $# == 6 && $2 == --user && $3 == 1234:2345 && $4 == minecraft-jv-a1b2c3 && $5 == send-command &&
      ( $6 == stop || $6 == 'say Server shutting down in 60 seconds' ) ]]
  else
   [[ $2 == minecraft-jv-a1b2c3 && $3 == rcon-cli ]] || return 1
   cat "$FIXTURE_ROOT/players"
  fi;;
 kill) return 0;;
 *) return 94;;esac
}
`
	// Use the production readiness function with the fixture's mocked commands.
	shared, err := os.ReadFile(filepath.Join("../../../mjust/libexec", "common.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const readinessStart = "\nwait_for_rcon() {\n"
	const functionEnd = "\n}\n"
	_, readiness, ok := strings.Cut(string(shared), readinessStart)
	if !ok {
		t.Fatal("common.sh is missing wait_for_rcon")
	}
	readiness, _, ok = strings.Cut(readiness, functionEnd)
	if !ok {
		t.Fatal("common.sh is missing the end of wait_for_rcon")
	}
	f.write("common.sh", common+readinessStart+readiness+functionEnd)
	for _, name := range []string{"minecraft-container-update", "setup-minecraft-image", "minecraft-container-plan.sh", "instance-context.sh", "migration-instance.sh", "interrupt-safety.sh", "operation-trace.sh", "update-policy.sh"} {
		data, err := os.ReadFile(filepath.Join("../../../mjust/libexec", name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "/usr/libexec/justvoxel/mjust/", f.root+"/")
		text = strings.ReplaceAll(text, "/usr/libexec/justvoxel/management-agent", f.root+"/management-agent")
		text = strings.ReplaceAll(text, "/etc/justvoxel/instances", f.root+"/instances")
		text = strings.ReplaceAll(text, "/etc/justvoxel/minecraft-network", f.root+"/network")
		f.write(name, text)
	}
	f.write("validate-instance-runtime-commit", "#!/bin/bash\n[[ $1 == jv-a1b2c3 ]]\n")
	f.write("api-client", `#!/bin/bash
[[ "$*" == "GET /v1/minecraft/instances/jv-a1b2c3/players" ]] || exit 1
jq -cn --argjson online "$(cat "$FIXTURE_ROOT/bedrock-players")" '{id:"jv-a1b2c3",state:"online",online:$online,maximum:20}'
`)
	f.write("verify-minecraft-stack", "#!/bin/bash\nif [[ -f $FIXTURE_ROOT/verify-new-fail && $(cat $FIXTURE_ROOT/running) == new-id ]]; then exit 22; fi\nif [[ -f $FIXTURE_ROOT/fail-old && $(jq -r .runtime.image_digest $FIXTURE_ROOT/instances/jv-a1b2c3/config.json) == $FIXTURE_OLD ]]; then exit 1; fi\nprintf 'verify %s\\n' \"$*\" >> \"$FIXTURE_ROOT/calls\"\n")
	f.write("management-agent", `#!/bin/bash
printf 'agent %s\n' "$*" >> "$FIXTURE_ROOT/calls"
if [[ $1 == instance-container-history ]]; then
 [[ $3 == jv-a1b2c3 ]] || exit 95
 history="$FIXTURE_ROOT/history.json"
 [[ -f $history ]] || printf '{"keep_previous_images":1,"previous_images":[]}' > "$history"
 case "$2" in
 status) jq --arg selected "$(jq -r .runtime.image_digest "$FIXTURE_ROOT/instances/$3/config.json")" '.previous_images |= map(select(.digest != $selected))' "$history";;
 record)
  [[ ! -f $FIXTURE_ROOT/history-fail ]] || exit 24
  jq --arg old "$4" --arg selected "$5" --arg image "$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL" '.previous_images=([if $old!="" and $old!=$selected then {digest:$old,image:$image,retained_at:"2026-10-27T00:00:00Z",size:1024} else empty end]+[.previous_images[]|select(.digest!=$old and .digest!=$selected)]) | .previous_images=.previous_images[:.keep_previous_images]' "$history" > "$history.tmp"
  mv "$history.tmp" "$history";;
 retention) jq --argjson n "$4" '.keep_previous_images=$n | .previous_images=.previous_images[:$n]' "$history" > "$history.tmp"; mv "$history.tmp" "$history";;
 *) exit 96;;esac
 exit
fi
[[ $2 == jv-a1b2c3 ]] || exit 95
case "$1" in
 instance-bedrock-repair-stopped)
  [[ $# == 2 && $(cat "$FIXTURE_ROOT/active") != active ]] || exit 95
  if flock -n "$FIXTURE_ROOT/lock" true; then exit 95; fi;;
 instance-bedrock-verify-running)
  [[ $# == 2 && $(cat "$FIXTURE_ROOT/active") == active && ! -e $FIXTURE_ROOT/legacy-booleans ]];;
 instance-container-publish)
  printf 'publish-state %s %s\n' "$(cat "$FIXTURE_ROOT/active")" "$(cat "$FIXTURE_ROOT/running")" >> "$FIXTURE_ROOT/calls"
  if [[ -e $FIXTURE_ROOT/instances/$2/pending.json ]]; then
   printf 'recover pending\n' >> "$FIXTURE_ROOT/calls"
   jq --arg digest "$FIXTURE_OLD" '.runtime.image_digest=$digest' "$FIXTURE_ROOT/instances/$2/config.json" > "$FIXTURE_ROOT/next"
   mv "$FIXTURE_ROOT/next" "$FIXTURE_ROOT/instances/$2/config.json"
   rm "$FIXTURE_ROOT/instances/$2/pending.json"
  fi
  if [[ $3 == "$FIXTURE_REMOTE" && -f $FIXTURE_ROOT/publish-fail ]]; then return_code=20; exit "$return_code"; fi
  jq --arg digest "$3" '.runtime.image_digest=$digest' "$FIXTURE_ROOT/instances/$2/config.json" > "$FIXTURE_ROOT/next"
  mv "$FIXTURE_ROOT/next" "$FIXTURE_ROOT/instances/$2/config.json"
  if [[ $3 == "$FIXTURE_REMOTE" && -f $FIXTURE_ROOT/publish-partial ]]; then
   touch "$FIXTURE_ROOT/instances/$2/pending.json"
   exit 21
  fi;;
 instance-version-backup) [[ ! -f $FIXTURE_ROOT/backup-fail ]] || exit 23; [[ $(cat "$FIXTURE_ROOT/active") == inactive ]];;
 *) exit 96;;esac
`)
	return f
}
func (f *containerFixture) write(name, text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, name), []byte(text), 0700); err != nil {
		f.t.Fatal(err)
	}
}
func (f *containerFixture) command(args ...string) *exec.Cmd {
	cmd := exec.Command("bash", append([]string{f.helper, "--instance", "jv-a1b2c3"}, args...)...)
	cmd.Env = f.environment()
	return cmd
}
func (f *containerFixture) environment() []string {
	return append(os.Environ(), "FIXTURE_ROOT="+f.root, "FIXTURE_REMOTE="+f.remote, "FIXTURE_OLD="+f.old,
		"FIXTURE_REPOSITORY="+f.repository, "FIXTURE_CHANNEL="+f.channel)
}
func (f *containerFixture) run(args ...string) ([]byte, error) {
	f.t.Helper()
	cmd := f.command(args...)
	trace, err := os.OpenFile(filepath.Join(f.root, "trace"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		f.t.Fatal(err)
	}
	defer trace.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		f.t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{writer}
	cmd.Env = append(cmd.Env, "JV_OPERATION_TRACE_FD=3")
	done := make(chan error)
	go func() {
		_, err := io.Copy(trace, reader)
		reader.Close()
		done <- err
	}()
	output, runErr := cmd.CombinedOutput()
	writer.Close()
	if err := <-done; err != nil {
		f.t.Fatalf("capture fixture trace: %v", err)
	}
	return output, runErr
}
func (f *containerFixture) status() minecraftContainerStatus {
	f.t.Helper()
	data, err := f.run("status")
	if err != nil {
		f.t.Fatalf("status fixture: %v %s", err, data)
	}
	var out minecraftContainerStatus
	if err = json.Unmarshal(data, &out); err != nil {
		f.t.Fatalf("status JSON: %s", data)
	}
	return out
}
func (f *containerFixture) text(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, name))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}
func (f *containerFixture) apply(plan minecraftContainerStatus, restart, backup, players bool) ([]byte, error) {
	return f.run("update", plan.PlanFingerprint, boolText(restart), boolText(backup), boolText(players))
}

func TestContainerHelperUsesCommittedSoftwareRepository(t *testing.T) {
	const javaRepo = "docker.io/itzg/minecraft-server"
	const bedrockRepo = "docker.io/itzg/minecraft-bedrock-server"
	for _, tt := range []struct {
		name, repository, software, version string
		pinned, failPublication             bool
	}{
		{"Java with cross-play", javaRepo, "paper", "26.2", true, false},
		{"Bedrock pinned image", bedrockRepo, "bedrock", "1.26.66.1", true, false},
		{"Bedrock previously unpinned image", bedrockRepo, "bedrock", "1.26.66.1", false, false},
		{"Bedrock failed publication rollback", bedrockRepo, "bedrock", "1.26.66.1", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newContainerImageFixture(t, tt.repository, "stable", tt.software, tt.version, tt.pinned)
			if !tt.failPublication {
				f.write("active", "inactive")
				f.write("running", "")
			}
			const config = "instances/jv-a1b2c3/config.json"
			const publish = "agent instance-container-publish jv-a1b2c3 "
			channel := tt.repository + ":stable"
			oldRef := channel
			if tt.pinned {
				oldRef = tt.repository + "@" + f.old
			}
			newRef := tt.repository + "@" + f.remote
			registry := "skopeo inspect --raw docker://" + channel
			assertCalls := func(wants ...string) string {
				t.Helper()
				calls := f.text("calls")
				unexpected := javaRepo
				if tt.repository == javaRepo {
					unexpected = bedrockRepo
				}
				if strings.Contains(calls, unexpected) {
					t.Fatalf("used unexpected repository %s in:\n%s", unexpected, calls)
				}
				for _, want := range wants {
					if !strings.Contains(calls, want+"\n") {
						t.Fatalf("missing call %q in:\n%s", want, calls)
					}
				}
				return calls
			}
			plan := f.status()
			if plan.Image != channel || plan.State != "update_available" || plan.PlanFingerprint == "" || plan.RestoreFingerprint == "" {
				t.Fatalf("wrong update plan: %+v", plan)
			}
			assertCalls(registry, "skopeo inspect --format {{.Digest}} docker://"+channel,
				"podman image inspect "+oldRef+" --format {{.Digest}}", "podman image exists "+newRef)

			history := f.text("history.json")
			f.write("calls", "")
			if tt.failPublication {
				f.write("publish-partial", "")
			}
			data, err := f.apply(plan, false, false, false)
			calls := assertCalls("podman pull "+newRef, "podman image inspect "+newRef+" --format {{.Digest}}", publish+f.remote)
			repair := strings.Index(calls, "agent instance-bedrock-repair-stopped jv-a1b2c3\n")
			if tt.software == "bedrock" && !tt.failPublication {
				if repair < 0 || repair >= strings.Index(calls, publish+f.remote) {
					t.Fatal("stopped Bedrock repair must precede image publication", calls)
				}
			} else if repair >= 0 {
				t.Fatal("repair ran outside stopped native Bedrock maintenance", calls)
			}
			// Initial planning, post-pull check, replanning and pre-publication check.
			if strings.Count(calls, registry+"\n") != 4 || !strings.Contains(f.text("trace"), "Checking "+channel+"...\n") {
				t.Fatalf("update did not recheck the reviewed channel:\n%s", calls)
			}
			if tt.failPublication {
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 21 {
					t.Fatalf("partial publication failure was lost: %v %s", err, data)
				}
				assertCalls(publish+f.old, "recover pending")
				if f.text("history.json") != history || f.text("running") != "old-id" || strings.Contains(f.text("trace"), "requires attention") {
					t.Fatal("failed publication did not preserve history and serving image")
				}
			} else {
				if err != nil || !strings.Contains(f.text(config), f.remote) {
					t.Fatalf("publication did not select the downloaded digest: %v %s", err, data)
				}
				// Restore the retained image without accessing the registry.
				f.write("remote", "offline")
				retained := f.status()
				if retained.State != "unavailable" || len(retained.PreviousImages) != 1 || retained.PreviousImages[0].Digest != f.old {
					t.Fatalf("previous image was not retained: %+v", retained)
				}
				f.write("calls", "")
				if data, err := f.run("restore", retained.RestoreFingerprint, "false", "false", "false", f.old); err != nil {
					t.Fatalf("restore: %v %s", err, data)
				}
				calls = assertCalls("podman image inspect "+tt.repository+"@"+f.old+" --format {{.Digest}}", publish+f.old)
				if strings.Contains(calls, "skopeo ") || strings.Contains(calls, "podman pull ") {
					t.Fatalf("restore accessed the registry:\n%s", calls)
				}
			}
			if !strings.Contains(f.text(config), f.old) {
				t.Fatal("previous digest was not restored")
			}
			f.write("calls", "")
			f.status()
			assertCalls("podman image inspect " + tt.repository + "@" + f.old + " --format {{.Digest}}")
		})
	}
}

func TestContainerHelperImageMatrixAndNoReleaseMetadata(t *testing.T) {
	for _, item := range []struct {
		name, want string
		setup      func(*containerFixture)
	}{
		{"new remote", "update_available", func(f *containerFixture) {}},
		{"missing local", "image_missing", func(f *containerFixture) { f.write("missing", "") }},
		{"remote failure", "unavailable", func(f *containerFixture) { f.write("remote", "invalid") }},
		{"current", "up_to_date", func(f *containerFixture) { f.write("remote", f.old) }},
	} {
		t.Run(item.name, func(t *testing.T) {
			f := newContainerFixture(t)
			item.setup(f)
			plan := f.status()
			if plan.State != item.want || plan.InstanceID != "jv-a1b2c3" || plan.Image != "docker.io/itzg/minecraft-server:stable" {
				t.Fatalf("%+v", plan)
			}
			if strings.Contains(f.text("calls"), "release") {
				t.Fatal("release metadata dependency")
			}
		})
	}
}
func TestContainerHelperPullOnlyPreservesRuntimeAndSibling(t *testing.T) {
	for _, active := range []bool{true, false} {
		t.Run(boolText(active), func(t *testing.T) {
			f := newContainerFixture(t)
			if !active {
				f.write("active", "inactive")
				f.write("running", "")
			}
			before := f.text("instances/jv-a1b2c3/config.json")
			sibling := f.text("instances/jv-sibling/config.json")
			plan := f.status()
			f.write("calls", "")
			if data, err := f.apply(plan, false, false, false); err != nil {
				t.Fatalf("pull: %v %s", err, data)
			}
			calls := f.text("calls")
			for _, forbidden := range []string{"systemctl start", "systemctl stop", "systemctl --no-block", "instance-version-backup", "verify "} {
				if strings.Contains(calls, forbidden) {
					t.Fatalf("pull-only used %s", forbidden)
				}
			}
			if !strings.Contains(calls, "podman pull docker.io/itzg/minecraft-server@"+f.remote) {
				t.Fatal("exact image not pulled")
			}
			var previous, next map[string]any
			_ = json.Unmarshal([]byte(before), &previous)
			_ = json.Unmarshal([]byte(f.text("instances/jv-a1b2c3/config.json")), &next)
			previous["runtime"].(map[string]any)["image_digest"] = f.remote
			a, _ := json.Marshal(previous)
			b, _ := json.Marshal(next)
			if string(a) != string(b) {
				t.Fatal("non-image settings changed")
			}
			if f.text("instances/jv-sibling/config.json") != sibling {
				t.Fatal("sibling changed")
			}
			status := f.status()
			want := "up_to_date"
			if active {
				want = "restart_needed"
			}
			if status.State != want {
				t.Fatalf("after pull: %+v", status)
			}
		})
	}
}
func TestContainerHelperRestartChecksOptionalBackupAndNoRedundantPull(t *testing.T) {
	for _, backup := range []bool{true, false} {
		t.Run(boolText(backup), func(t *testing.T) {
			f := newContainerFixture(t)
			plan := f.status()
			if data, err := f.apply(plan, true, backup, false); err != nil {
				t.Fatalf("restart: %v %s", err, data)
			}
			calls := f.text("calls")
			if strings.Contains(calls, "instance-version-backup") != backup {
				t.Fatal("backup choice lost")
			}
			for _, want := range []string{"systemctl --no-block stop minecraft-jv-a1b2c3.service", "systemctl start minecraft-jv-a1b2c3.service", "verify --instance jv-a1b2c3 26.2"} {
				if !strings.Contains(calls, want) {
					t.Fatalf("missing %s", want)
				}
			}
			if f.status().State != "up_to_date" {
				t.Fatal("restart not verified")
			}
		})
	}
	f := newContainerFixture(t)
	plan := f.status()
	if data, err := f.apply(plan, false, false, false); err != nil {
		t.Fatalf("%v %s", err, data)
	}
	plan = f.status()
	f.write("calls", "")
	if data, err := f.apply(plan, true, false, false); err != nil {
		t.Fatalf("%v %s", err, data)
	}
	if strings.Contains(f.text("calls"), "podman pull") {
		t.Fatal("restart pulled the same image")
	}
}
func TestContainerHelperFailsClosedBeforeDisruption(t *testing.T) {
	for _, reason := range []string{"stale", "unknown players", "online players", "stopped"} {
		t.Run(reason, func(t *testing.T) {
			f := newContainerFixture(t)
			if reason == "stopped" {
				f.write("active", "inactive")
				f.write("running", "")
			}
			plan := f.status()
			switch reason {
			case "stale":
				f.write("remote", "sha256:"+strings.Repeat("3", 64))
			case "unknown players":
				f.write("players", "unavailable")
			case "online players":
				f.write("players", "There are 1 of a max of 20 players online: Alex")
			}
			f.write("calls", "")
			if _, err := f.apply(plan, true, false, false); err == nil {
				t.Fatal("unsafe restart accepted")
			}
			if reason == "stale" && strings.Contains(f.text("calls"), "podman pull") {
				t.Fatal("stale plan pulled before rejection")
			}
			for _, forbidden := range []string{"systemctl start", "systemctl stop", "systemctl --no-block", "instance-container-publish", "instance-version-backup"} {
				if strings.Contains(f.text("calls"), forbidden) {
					t.Fatalf("unsafe mutation %s", forbidden)
				}
			}
		})
	}
}

func TestContainerHelperExplicitPlayerConfirmation(t *testing.T) {
	f := newContainerFixture(t)
	f.write("players", "There are 1 of a max of 20 players online: Alex")
	plan := f.status()
	if data, err := f.apply(plan, true, false, true); err != nil {
		t.Fatalf("confirmed restart: %v %s", err, data)
	}
	if !strings.Contains(f.text("calls"), "systemctl --no-block stop minecraft-jv-a1b2c3.service") {
		t.Fatal("confirmed graceful stop missing")
	}
}

func TestContainerTagMovementDuringPullDoesNotPublishOrDisrupt(t *testing.T) {
	f := newContainerFixture(t)
	plan := f.status()
	f.write("move-remote", "sha256:"+strings.Repeat("3", 64))
	f.write("calls", "")
	if _, err := f.apply(plan, false, false, false); err == nil {
		t.Fatal("tag changed during pull but apply succeeded")
	}
	for _, forbidden := range []string{"instance-container-publish", "systemctl start", "systemctl stop", "systemctl --no-block", "instance-version-backup"} {
		if strings.Contains(f.text("calls"), forbidden) {
			t.Fatalf("moving tag invoked %s", forbidden)
		}
	}
}

func TestContainerStoppedMissingImageCanBeAcknowledgedWithoutStarting(t *testing.T) {
	f := newContainerFixture(t)
	f.write("active", "inactive")
	f.write("running", "")
	f.write("missing", "")
	f.write("calls", "")
	if data, err := f.run("verify"); err != nil {
		t.Fatalf("safe missing-image retry stranded: %v %s", err, data)
	}
	for _, forbidden := range []string{"systemctl start", "systemctl stop", "instance-container-publish", "podman pull"} {
		if strings.Contains(f.text("calls"), forbidden) {
			t.Fatalf("acknowledgement invoked %s", forbidden)
		}
	}
}

func TestContainerFailedPullPreservesSelectedDigestAndHistory(t *testing.T) {
	f := newContainerFixture(t)
	plan := f.status()
	before := f.text("instances/jv-a1b2c3/config.json")
	history := f.text("history.json")
	f.write("pull-fail", "")
	if _, err := f.apply(plan, true, true, true); err == nil {
		t.Fatal("failed pull succeeded")
	}
	if f.text("instances/jv-a1b2c3/config.json") != before || f.text("history.json") != history {
		t.Fatal("failed pull published image or history")
	}
	for _, forbidden := range []string{"instance-container-publish", "instance-container-history record", "systemctl --no-block", "instance-version-backup"} {
		if strings.Contains(f.text("calls"), forbidden) {
			t.Fatal(forbidden)
		}
	}
}
func TestContainerSuccessfulUpdateRetainsServingImageAndRestoresExactImage(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(boolText(running), func(t *testing.T) {
			f := newContainerFixture(t)
			if !running {
				f.write("active", "inactive")
				f.write("running", "")
			}
			if data, err := f.apply(f.status(), running, false, false); err != nil {
				t.Fatalf("update: %v %s", err, data)
			}
			status := f.status()
			if status.KeepPreviousImages != 1 || len(status.PreviousImages) != 1 || status.PreviousImages[0].Digest != f.old {
				t.Fatalf("history: %+v", status)
			}
			// Restore remains possible without consulting the moving tag/registry.
			f.write("remote", "offline")
			status = f.status()
			f.write("calls", "")
			if data, err := f.run("restore", status.RestoreFingerprint, boolText(running), boolText(running), "false", f.old); err != nil {
				t.Fatalf("restore: %v %s", err, data)
			}
			calls := f.text("calls")
			if strings.Contains(calls, "podman pull") {
				t.Fatal("restore fetched a moving image")
			}
			if !strings.Contains(calls, "instance-container-publish jv-a1b2c3 "+f.old) {
				t.Fatal("restore lost exact digest")
			}
			if running {
				for _, want := range []string{"systemctl --no-block stop", "instance-version-backup", "systemctl start", "verify --instance"} {
					if !strings.Contains(calls, want) {
						t.Fatal(want)
					}
				}
			} else if strings.Contains(calls, "systemctl start") || strings.Contains(calls, "systemctl --no-block") {
				t.Fatal("stopped restore disrupted server")
			}
			after := f.status()
			if len(after.PreviousImages) != 1 || after.PreviousImages[0].Digest != f.remote {
				t.Fatalf("undo restore lost: %+v", after)
			}
		})
	}
}
func TestContainerRestoreFailureRecoversPreviouslySelectedDigest(t *testing.T) {
	f := newContainerFixture(t)
	if data, err := f.apply(f.status(), true, false, false); err != nil {
		t.Fatalf("%v %s", err, data)
	}
	plan := f.status()
	history := f.text("history.json")
	f.write("calls", "")
	f.write("fail-old", "")
	if _, err := f.run("restore", plan.RestoreFingerprint, "true", "false", "false", f.old); err == nil {
		t.Fatal("failed verification accepted")
	}
	if !strings.Contains(f.text("instances/jv-a1b2c3/config.json"), f.remote) || f.text("running") != "new-id" {
		t.Fatal("previous selection/runtime not recovered")
	}
	if f.text("history.json") != history {
		t.Fatal("failed restore changed history")
	}
}
func TestContainerRestorePlayerConfirmationPrecedesShutdown(t *testing.T) {
	f := newContainerFixture(t)
	if data, err := f.apply(f.status(), true, false, false); err != nil {
		t.Fatalf("%v %s", err, data)
	}
	plan := f.status()
	f.write("players", "There are 1 of a max of 20 players online: Alex")
	f.write("calls", "")
	if _, err := f.run("restore", plan.RestoreFingerprint, "true", "false", "false", f.old); err == nil {
		t.Fatal("missing player confirmation accepted")
	}
	if strings.Contains(f.text("calls"), "systemctl --no-block") || strings.Contains(f.text("calls"), "instance-container-publish") {
		t.Fatal("disrupted before confirmation")
	}
	if data, err := f.run("restore", plan.RestoreFingerprint, "true", "false", "true", f.old); err != nil {
		t.Fatalf("%v %s", err, data)
	}
}

func TestContainerHelperRestartTransactionOrder(t *testing.T) {
	for _, backup := range []bool{false, true} {
		t.Run(boolText(backup), func(t *testing.T) {
			f := newContainerFixture(t)
			plan := f.status()
			f.write("calls", "")
			if data, err := f.apply(plan, true, backup, false); err != nil {
				t.Fatalf("%v %s", err, data)
			}
			calls := f.text("calls")
			order := []string{"podman pull", "podman image inspect docker.io/itzg/minecraft-server@" + f.remote + " --format {{.Digest}}", "agent instance-container-publish jv-a1b2c3 " + f.remote, "publish-state active old-id", "systemctl --no-block stop minecraft-jv-a1b2c3.service"}
			if backup {
				order = append(order, "agent instance-version-backup jv-a1b2c3")
			}
			order = append(order, "systemctl start minecraft-jv-a1b2c3.service", "podman exec minecraft-jv-a1b2c3 rcon-cli list", "podman inspect minecraft-jv-a1b2c3 --format {{.Image}}", "verify --instance jv-a1b2c3 26.2", "agent instance-container-history record")
			for _, want := range order {
				pos := strings.Index(calls, want)
				if pos < 0 {
					t.Fatalf("missing ordered call %q in %s", want, calls)
				}
				calls = calls[pos+len(want):]
			}
			trace := f.text("trace")
			for _, want := range []string{"STAGE Publishing selected image", "instance-container-publish", "STAGE Gracefully stopping selected server", "$ systemctl --no-block stop minecraft-jv-a1b2c3.service\n[exit 0]", "STAGE Starting and verifying selected server", "$ systemctl start minecraft-jv-a1b2c3.service\n[exit 0]"} {
				if !strings.Contains(trace, want) {
					t.Fatalf("missing trace %q: %s", want, trace)
				}
			}
		})
	}
}

func TestBedrockContainerUpdateUsesStartupRepairHandoff(t *testing.T) {
	f := newContainerImageFixture(t, "docker.io/itzg/minecraft-bedrock-server", "stable", "bedrock", "1.26.66.1", true)
	f.write("legacy-booleans", "")
	f.write("bedrock-players", "1")
	if _, err := f.apply(f.status(), true, false, false); err == nil {
		t.Fatal("container update bypassed player confirmation")
	}
	calls := f.text("calls")
	if strings.Contains(calls, "send-command stop") || strings.Contains(calls, "instance-bedrock-repair-stopped") ||
		strings.Contains(calls, "Bedrock ExecStartPre repair") {
		t.Fatal("unconfirmed update changed the running server", calls)
	}
	f.write("calls", "")
	if data, err := f.apply(f.status(), true, false, true); err != nil {
		t.Fatalf("%v %s", err, data)
	}
	calls = f.text("calls")
	if strings.Contains(calls, "rcon-cli") || strings.Contains(calls, "instance-bedrock-repair-stopped") {
		t.Fatal("Bedrock update used Java readiness or tried to repair before shutdown", calls)
	}
	for _, want := range []string{
		"podman exec --user 1234:2345 minecraft-jv-a1b2c3 send-command say Server shutting down in 60 seconds",
		"podman exec --user 1234:2345 minecraft-jv-a1b2c3 send-command stop", "systemctl --no-block stop", "flock -u 9",
		"systemctl start", "Bedrock ExecStartPre repair", "flock 9", "agent instance-bedrock-verify-running jv-a1b2c3",
	} {
		_, remaining, found := strings.Cut(calls, want)
		if !found {
			t.Fatal("missing or out-of-order native Bedrock update step", want, calls)
		}
		calls = remaining
	}
}

func TestContainerHelperMaintenanceLockHandoff(t *testing.T) {
	for _, failStart := range []bool{false, true} {
		t.Run(boolText(failStart), func(t *testing.T) {
			f := newContainerFixture(t)
			plan := f.status()
			f.write("calls", "")
			if failStart {
				f.write("start-fail", "")
			}
			data, err := f.apply(plan, true, false, false)
			if failStart {
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 19 {
					t.Fatalf("start status not preserved: %v %s", err, data)
				}
				if f.text("running") != "old-id" || !strings.Contains(f.text("instances/jv-a1b2c3/config.json"), f.old) {
					t.Fatal("failed start did not recover old selection and server")
				}
			} else if err != nil {
				t.Fatalf("start under lock handoff: %v %s", err, data)
			}
			calls := f.text("calls")
			if strings.Contains(calls, "crossplay lock blocked") {
				t.Fatalf("ExecStartPre encountered updater lock: %s", calls)
			}
			order := []string{
				"flock -n 9\n",
				"agent instance-container-publish jv-a1b2c3 " + f.remote,
				"systemctl --no-block stop minecraft-jv-a1b2c3.service",
				"flock -u 9\n",
				"systemctl start minecraft-jv-a1b2c3.service",
				"crossplay lock acquired\n",
				"flock 9\n",
			}
			if failStart {
				order = append(order,
					"systemctl stop minecraft-jv-a1b2c3.service",
					"agent instance-container-publish jv-a1b2c3 "+f.old,
					"flock -u 9\n",
					"systemctl start minecraft-jv-a1b2c3.service",
					"crossplay lock acquired\n",
					"flock 9\n",
				)
			}
			order = append(order,
				"podman exec minecraft-jv-a1b2c3 rcon-cli list",
				"podman inspect minecraft-jv-a1b2c3 --format {{.Image}}",
				"verify --instance jv-a1b2c3 26.2",
			)
			if !failStart {
				order = append(order, "agent instance-container-history record")
			} else if strings.Contains(calls, "instance-container-history record") {
				t.Fatal("failed start recorded history")
			}
			for _, want := range order {
				pos := strings.Index(calls, want)
				if pos < 0 {
					t.Fatalf("missing ordered call %q in %s", want, calls)
				}
				calls = calls[pos+len(want):]
			}
		})
	}
}

func TestContainerHelperFailureRecoveryMatchesStoppedState(t *testing.T) {
	for _, failure := range []string{"publish-fail", "publish-partial", "stop-fail", "start-fail", "verify-new-fail", "wrong-new-id", "backup-fail"} {
		t.Run(failure, func(t *testing.T) {
			f := newContainerFixture(t)
			plan := f.status()
			history := f.text("history.json")
			f.write("calls", "")
			f.write(failure, "")
			if data, err := f.apply(plan, true, failure == "backup-fail", false); err == nil {
				t.Fatalf("failure accepted: %s", data)
			}
			calls, trace := f.text("calls"), f.text("trace")
			if f.text("active") != "active" || f.text("running") != "old-id" {
				t.Fatalf("old server not recovered: %s\n%s", calls, trace)
			}
			var record struct {
				Runtime struct {
					ImageDigest string `json:"image_digest"`
				} `json:"runtime"`
			}
			if err := json.Unmarshal([]byte(f.text("instances/jv-a1b2c3/config.json")), &record); err != nil {
				t.Fatal(err)
			}
			if record.Runtime.ImageDigest != f.old {
				t.Fatal("old selection not restored")
			}
			if f.text("history.json") != history || strings.Contains(calls, "instance-container-history record") {
				t.Fatal("failed update wrote history")
			}
			if strings.Contains(trace, "recovery is incomplete") || strings.Contains(trace, "requires attention") {
				t.Fatalf("false recovery failure: %s", trace)
			}
			stopped := failure == "start-fail" || failure == "verify-new-fail" || failure == "wrong-new-id" || failure == "backup-fail"
			if !stopped {
				for _, forbidden := range []string{"systemctl start", "systemctl stop"} {
					if strings.Contains(calls, forbidden) {
						t.Fatalf("unnecessary lifecycle mutation %s: %s", forbidden, calls)
					}
				}
				if failure != "stop-fail" && strings.Contains(calls, "systemctl --no-block") {
					t.Fatal("publication failure stopped server")
				}
			} else {
				for _, want := range []string{"agent instance-container-publish jv-a1b2c3 " + f.old, "systemctl start minecraft-jv-a1b2c3.service", "podman inspect minecraft-jv-a1b2c3 --format {{.Image}}", "verify --instance jv-a1b2c3 26.2"} {
					if !strings.Contains(calls, want) {
						t.Fatalf("recovery missing %s: %s", want, calls)
					}
				}
			}
			if failure == "publish-partial" && !strings.Contains(calls, "recover pending") {
				t.Fatal("pending publication not recovered")
			}
			code := map[string]string{"publish-fail": "20", "publish-partial": "21", "stop-fail": "18", "start-fail": "19", "verify-new-fail": "22", "backup-fail": "23"}[failure]
			if code != "" && !strings.Contains(trace, "[exit "+code+"]") {
				t.Fatalf("command failure missing from trace: %s", trace)
			}
		})
	}
}

func TestContainerHelperStopObservesContainerUntilShutdownCompletes(t *testing.T) {
	f := newContainerFixture(t)
	f.write("stop-check", `#!/bin/bash
set -Eeuo pipefail
source "$FIXTURE_ROOT/common.sh"
source "$FIXTURE_ROOT/interrupt-safety.sh"
source "$FIXTURE_ROOT/migration-instance.sh"
JV_INSTANCE_UNIT=minecraft-jv-a1b2c3.service
JV_INSTANCE_CONTAINER=minecraft-jv-a1b2c3
MINECRAFT_SERVER_TYPE=paper
jv_begin_minecraft_stop
[[ $(cat "$FIXTURE_ROOT/active") == deactivating ]]
[[ $(podman inspect --format '{{.State.Running}}' "$JV_INSTANCE_CONTAINER") == true ]]
[[ $(podman inspect "$JV_INSTANCE_CONTAINER" --format '{{.State.Running}}') == true ]]
jv_minecraft_still_running
jv_wait_minecraft_stopped
[[ $(cat "$FIXTURE_ROOT/active") == inactive ]]
[[ $(podman inspect --format '{{.State.Running}}' "$JV_INSTANCE_CONTAINER") == false ]]
! jv_minecraft_still_running
`)
	f.helper = filepath.Join(f.root, "stop-check")
	if data, err := f.run(); err != nil {
		t.Fatalf("shutdown observation: %v %s", err, data)
	}
}

func TestContainerHelperUpdateRestoreUpdate(t *testing.T) {
	for _, keep := range []string{"1", "2"} {
		t.Run(keep, func(t *testing.T) {
			f := newContainerFixture(t)
			if data, err := f.run("retention", keep); err != nil {
				t.Fatalf("%v %s", err, data)
			}
			check := func(selected, running, previous string) {
				t.Helper()
				status := f.status()
				if f.text("active") != "active" || f.text("running") != running || !strings.Contains(f.text("instances/jv-a1b2c3/config.json"), selected) {
					t.Fatal("serving identity changed")
				}
				if status.KeepPreviousImages != int(keep[0]-'0') || len(status.PreviousImages) != 1 || status.PreviousImages[0].Digest != previous {
					t.Fatalf("history: %+v", status)
				}
			}
			if data, err := f.apply(f.status(), true, false, false); err != nil {
				t.Fatalf("update: %v %s", err, data)
			}
			check(f.remote, "new-id", f.old)
			plan := f.status()
			if data, err := f.run("restore", plan.RestoreFingerprint, "true", "false", "false", f.old); err != nil {
				t.Fatalf("restore: %v %s", err, data)
			}
			check(f.old, "old-id", f.remote)
			if data, err := f.apply(f.status(), true, false, false); err != nil {
				t.Fatalf("update again: %v %s", err, data)
			}
			check(f.remote, "new-id", f.old)
		})
	}
}
