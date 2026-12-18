#!/usr/bin/bash
# Source fixtures only. No containment probe, image pulls or workload startup.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
export GOMAXPROCS=2 PYTHONDONTWRITEBYTECODE=1
failures=0
log=$(mktemp) || exit 1
trap 'rm -f -- "$log"' EXIT
suite() {
    local name=$1 status
    shift
    printf '\n=== %s ===\n' "$name"
    "$@" 2>&1 | tee "$log"
    status=$?
    if grep -Eq '(^[[:space:]]*--- SKIP:|skipped=[1-9]|^SKIP[: ])' "$log"; then
        printf 'SKIP detected in %s, required coverage incomplete\n' "$name"
        status=1
    fi
    if (( status )); then (( failures+=1 )); fi
    printf 'RESULT %s EXIT=%s\n' "$name" "$status"
}
private_fixture() {
    if (( EUID == 0 )); then
        "$@"
    elif command -v podman >/dev/null; then
        podman unshare "$@"
    else
        echo 'SKIP: rootless podman unshare unavailable'
        return 1
    fi
}
suite diff git diff --check
for path in management/cmd/justvoxel-management-agent/minecraft_instance_memory.go mjust/libexec/validate-instance-start-memory tests/test-instance-start-memory.py; do
    suite "$path" git diff --exit-code e30e9b7c -- "$path"
done
suite signaling python3 -IB tests/crossplay-translation/test_signaling.py
suite network python3 -B tests/test-minecraft-network-runtime.py -v
suite migration private_fixture python3 -B tests/network-native-migration.py
suite ownership private_fixture python3 -B tests/test-managed-crossplay-mods.py -v
for name in instance-backups instance-restore migration-workflow; do
    suite "$name" private_fixture bash "tests/test-$name.sh"
done
for name in managed-crossplay version-policy-preview verify-minecraft-stack admin-version-status migration-archive migration-api-review migration-transaction migration-preactivation-failure migration-staging-authority migration-export-staging-order migration-source-ownership; do
    suite "$name" bash "tests/test-$name.sh"
done
agent=(go -C management test -count=1 -v -p 2 -parallel 2 ./cmd/justvoxel-management-agent)
suite agent env JV_VERIFY_QUADLET=1 "${agent[@]}" -run '^Test(Cycle3C|MinecraftNetwork|Network(Compatibility|RuntimePolling|StatusPublishes|MemoryCapacity|Overlay|OwnsSelected|Unselected|Public|Prospective|CapacityFailure|Membership|ApplyAfter)|IndividualMemoryIncludesNetwork|PublicStopUsesAuthoritativeMembership|InstanceBackup|IndependentRestore|Translation)'
suite crossplay-selection "${agent[@]}" -run '^Test(SwitchProductionTargetConfigurationMatrix|SetupImagePreservesServerSoftwareRequirements)$'
suite switch-ownership private_fixture "${agent[@]}" -run '^TestSwitchNeoForgeManagedArtifactsStayBoundToSourceLoader$'
suite native-publication private_fixture "${agent[@]}" -run '^Test(NativeMigration|Migration)'
printf '\nFailed or incomplete suites: %d\n' "$failures"
(( failures == 0 ))
