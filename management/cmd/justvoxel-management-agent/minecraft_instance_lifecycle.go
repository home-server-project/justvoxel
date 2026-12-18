package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var instanceSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var instanceFirewallZonePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var instancePlayerListPattern = regexp.MustCompile(`^There are ([0-9]+) of a max of ([0-9]+) players online:?[ \t]*([^\r\n]*)$`)

type instanceRuntimeStatus struct {
	ID                 string `json:"id"`
	State              string `json:"state"`
	StartOnBoot        bool   `json:"start_on_boot"`
	Message            string `json:"message,omitempty"`
	ConsoleUnavailable bool   `json:"console_unavailable,omitempty"`

	// Only a failed unit with a quiescent container and no job is resettable.
	resettableFailure      bool
	inactiveFailure        bool
	containerRunning       bool
	startPreQuiescent      bool
	containerQuiescent     bool
	containerExited        bool
	automaticallyRestarted bool
	// Separate systemd, podman ps and inspect calls can straddle container exit.
	shutdownObservationTransient bool
}

func instanceRestartPending(substate string) bool {
	switch substate {
	case "dead-before-auto-restart", "failed-before-auto-restart", "auto-restart", "auto-restart-queued":
		return true
	default:
		return false
	}
}

func (b *instanceRuntimeBackend) observeRaw(ctx context.Context, id string) (instanceRuntimeStatus, error) {
	return b.observeRawRuntime(ctx, id, false)
}

const instanceRuntimeProperties = "LoadState,ActiveState,SubState,Job"

func (b *instanceRuntimeBackend) observeRawRuntime(ctx context.Context, id string, checkRestarts bool) (instanceRuntimeStatus, error) {
	result := instanceRuntimeStatus{ID: id, State: "unavailable"}
	if !instanceIDPattern.MatchString(id) {
		return result, errInstanceID
	}
	properties := instanceRuntimeProperties
	if checkRestarts {
		properties += ",NRestarts"
	}
	output, err := b.command(ctx, "systemctl", "show", "--property="+properties, "--", "minecraft-"+id+".service")
	if err != nil {
		return result, instanceRuntimeFailure("Systemd instance state is unavailable.")
	}
	props := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if _, duplicate := props[key]; !ok || duplicate {
			return result, instanceRuntimeFailure("Systemd instance state is invalid.")
		}
		props[key] = value
	}
	if value, present := props["NRestarts"]; checkRestarts && present {
		restarts, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return result, instanceRuntimeFailure("Systemd restart count is unavailable.")
		}
		result.automaticallyRestarted = restarts > 0
	}
	switch props["LoadState"] {
	case "not-found":
		props["ActiveState"] = "inactive"
	case "loaded":
	default:
		return result, instanceRuntimeFailure("Generated instance unit is unavailable or invalid.")
	}
	switch props["ActiveState"] {
	case "activating", "deactivating", "failed", "active", "inactive":
	default:
		return result, instanceRuntimeFailure("Instance service state is unavailable.")
	}
	output, err = b.command(ctx, "podman", "ps", "--all", "--filter", "name=^minecraft-"+id+"$", "--format", "{{.Names}}")
	if err != nil {
		return result, instanceRuntimeFailure("Instance container state is unavailable.")
	}
	containerState := "absent"
	containerExit := 0
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 1 || fields[0] != "minecraft-"+id {
			return result, instanceRuntimeFailure("Instance container evidence is invalid.")
		}
		if containerState != "absent" {
			return result, instanceRuntimeFailure("Duplicate instance container evidence.")
		}
		stateOutput, err := b.command(ctx, "podman", "inspect", "--type", "container", "--format", "{{.State.Status}} {{.State.ExitCode}}", "minecraft-"+id)
		if err != nil {
			result.shutdownObservationTransient = true
			return result, instanceRuntimeFailure("Instance container inspection is unavailable.")
		}
		stateFields := strings.Fields(string(stateOutput))
		if len(stateFields) != 2 {
			return result, instanceRuntimeFailure("Instance container inspection is invalid.")
		}
		containerExit, err = strconv.Atoi(stateFields[1])
		if err != nil || containerExit < 0 || containerExit > 255 {
			return result, instanceRuntimeFailure("Instance container exit status is invalid.")
		}
		containerState = stateFields[0]
		if containerState == "absent" {
			return result, instanceRuntimeFailure("Instance container inspection is invalid.")
		}
	}
	idle := systemdJobIdle([]byte(props["Job"]), nil)
	if props["LoadState"] == "not-found" {
		if containerState != "absent" || !idle {
			return result, instanceRuntimeFailure("Container or queued job exists without its configured service.")
		}
		result.State = "configured"
		return result, nil
	}
	result.shutdownObservationTransient = containerState == "stopping" || containerState == "removing"
	result.containerRunning = containerState == "running"
	exited := containerState == "exited" || containerState == "stopped"
	containerQuiescent := containerState == "absent" || exited
	if checkRestarts {
		result.containerExited = exited
		result.containerQuiescent = containerQuiescent
	}
	quiescent := containerQuiescent || containerState == "created"
	if !quiescent && containerState != "running" && containerState != "paused" && containerState != "starting" && containerState != "stopping" && containerState != "removing" && containerState != "restarting" {
		return result, instanceRuntimeFailure("Instance container state is invalid.")
	}
	switch {
	case props["ActiveState"] == "deactivating":
		result.State = "stopping"
	case instanceRestartPending(props["SubState"]):
		result.State = "restart_pending"
	case props["ActiveState"] == "activating":
		result.State = "starting"
		result.startPreQuiescent = props["SubState"] == "start-pre" && !idle && quiescent
	case !idle:
		result.State = "transitioning"
	case props["ActiveState"] == "failed":
		if !quiescent {
			return result, instanceRuntimeFailure("Failed service still has a live or transitioning container.")
		}
		result.State = "failed"
		result.resettableFailure = true
	case props["ActiveState"] == "active" && !quiescent && containerState != "running":
		result.State = "transitioning"
	case props["ActiveState"] == "active":
		if containerState == "running" {
			result.State = "running"
		} else {
			result.State = "failed"
			result.shutdownObservationTransient = result.shutdownObservationTransient ||
				containerState == "absent" || containerState == "exited" || containerState == "stopped"
		}
	case !quiescent:
		return result, instanceRuntimeFailure("Container state disagrees with the stopped service.")
	default:
		result.State = "stopped"
		if containerState == "exited" && containerExit != 0 {
			result.State = "failed"
			result.inactiveFailure = true
			result.shutdownObservationTransient = true
		}
	}
	return result, nil
}
func (b *instanceRuntimeBackend) observe(ctx context.Context, id string) (instanceRuntimeStatus, error) {
	return b.observeRuntime(ctx, id, false)
}

func (b *instanceRuntimeBackend) observeRuntime(ctx context.Context, id string, checkRestarts bool) (instanceRuntimeStatus, error) {
	status := instanceRuntimeStatus{ID: id, State: "unavailable"}
	record, err := b.readRecord(id)
	if err != nil {
		return status, err
	}
	status.StartOnBoot = record.Runtime.StartOnBoot
	pending, err := b.pending(id)
	if err != nil || pending {
		status.State = "recovery_required"
		status.Message = errInstanceRecovery.Error()
		if networkPending(b) != nil {
			status.Message = "Minecraft Network needs recovery. Open Network and choose Retry recovery."
		}
		return status, nil
	}
	if record.EnvironmentSHA256 == "" {
		raw, err := b.observeRaw(ctx, id)
		if err != nil {
			return status, err
		}
		if raw.State != "configured" {
			status.State = "invalid_configuration"
			status.Message = "Uncommitted runtime evidence exists."
			return status, nil
		}
		status.State = "configured"
		return status, nil
	}
	if err = b.verifyLive(record); err != nil {
		status.State = "invalid_configuration"
		status.Message = "Committed runtime files are unavailable or inconsistent."
		return status, nil
	}
	raw, err := b.observeRawRuntime(ctx, id, checkRestarts)
	raw.StartOnBoot = status.StartOnBoot
	if err == nil && raw.State == "configured" {
		raw.State = "unavailable"
		err = instanceRuntimeFailure("Committed instance has no generated systemd unit.")
	}
	if err != nil {
		raw.Message = err.Error()
		return raw, err
	}
	if err = b.storage(ctx, "validate", record); err != nil {
		raw.State = "unavailable"
		raw.Message = "Configured instance storage is unavailable."
		return raw, err
	}
	return raw, nil
}

type instancePlayersConfirmation struct {
	Players instancePlayers
	Names   []string
}

func (e *instancePlayersConfirmation) Error() string {
	return "Players are online; explicit interruption confirmation is required."
}

func (b *instanceRuntimeBackend) action(ctx context.Context, id, action string) error {
	return b.actionWithWarnings(ctx, id, action, false)
}

const javaInterruptionReadinessRetries = 30
const javaInterruptionReadinessInterval = 2 * time.Second
const javaInterruptionReadinessWindow = 60 * time.Second

// Service/container readiness does not prove Java's RCON listener is ready.
// Only player-aware interruption waits; other console queries remain immediate.
func (b *instanceRuntimeBackend) waitForJavaPlayersForInterruption(ctx context.Context, id string) (instancePlayers, []byte, error) {
	return b.waitForJavaPlayersForInterruptionWithin(ctx, id, javaInterruptionReadinessWindow)
}

func (b *instanceRuntimeBackend) waitForJavaPlayersForInterruptionWithin(parent context.Context, id string, window time.Duration) (players instancePlayers, raw []byte, err error) {
	ctx, cancel := context.WithTimeout(parent, window)
	defer cancel()
	unknown := instancePlayers{ID: id, State: "unknown"}
	// State commands, RCON, and pauses share one deadline. Prefer the caller's
	// error; expiry of our own window must retain the safe lifecycle message.
	defer func() {
		if parent.Err() != nil {
			players, raw, err = unknown, nil, parent.Err()
		} else if ctx.Err() != nil {
			players, raw, err = unknown, nil, instanceRuntimeFailure("Instance console did not become ready; the instance was not interrupted.")
		}
	}()
	checkRunning := func() error {
		state, err := b.observeRaw(ctx, id)
		if err != nil {
			return err
		}
		if state.State != "running" {
			return instanceRuntimeFailure("Instance player presence cannot be safely determined in its current state.")
		}
		return nil
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return unknown, nil, err
		}
		raw, err := b.rcon(ctx, id, "list")
		if ctx.Err() != nil {
			return unknown, nil, ctx.Err()
		}
		if err == nil {
			players, parseErr := parseInstancePlayers(id, raw)
			if parseErr == nil && attempt > 0 {
				if err = checkRunning(); err != nil {
					return unknown, nil, err
				}
			}
			return players, raw, parseErr
		}
		if errors.Is(err, errInstanceConsoleResponseTooLarge) {
			return unknown, nil, err
		}
		if err = checkRunning(); err != nil {
			return unknown, nil, err
		}
		if attempt == javaInterruptionReadinessRetries {
			return unknown, nil, instanceRuntimeFailure("Instance console did not become ready; the instance was not interrupted.")
		}
		if err = b.waitMaintenance(ctx, javaInterruptionReadinessInterval); err != nil {
			return unknown, nil, err
		}
		if err = ctx.Err(); err != nil {
			return unknown, nil, err
		}
		// Recheck after the pause before issuing another console query.
		if err = checkRunning(); err != nil {
			return unknown, nil, err
		}
	}
}

func (b *instanceRuntimeBackend) actionWithWarnings(ctx context.Context, id, action string, warnings bool) error {
	if !instanceIDPattern.MatchString(id) {
		return errInstanceID
	}
	if action != "start" && action != "stop" && action != "restart" {
		return instanceRuntimeFailure("Invalid instance action.")
	}
	record, err := b.readRecord(id)
	if err != nil {
		return err
	}
	if err = b.verifyLive(record); err != nil {
		return err
	}
	return b.actionWithVerifiedRecordWarnings(ctx, record, action, warnings)
}

// Callers must verify committed runtime evidence before sharing the normal
// player checks and graceful shutdown path.
func (b *instanceRuntimeBackend) actionWithVerifiedRecordWarnings(ctx context.Context, record instanceRuntimeRecord, action string, warnings bool) error {
	id := record.Runtime.ID
	var err error
	if err = b.storage(ctx, "validate", record); err != nil {
		return err
	}
	state, err := b.observeRaw(ctx, id)
	if err != nil {
		return err
	}
	return b.actionWithObservedRecordWarnings(ctx, record, state, action, warnings, nil)
}

// Delete supplies a final pre-stop check. Requery a previously empty server
// after that check, and require a clean shutdown before retiring world data.
func (b *instanceRuntimeBackend) actionWithObservedRecordWarnings(ctx context.Context, record instanceRuntimeRecord, state instanceRuntimeStatus, action string, warnings bool, beforeStop func() error) error {
	return b.actionWithObservedRecordShutdown(ctx, record, state, action, warnings, beforeStop, false)
}

func (b *instanceRuntimeBackend) actionWithObservedRecordShutdown(ctx context.Context, record instanceRuntimeRecord, state instanceRuntimeStatus, action string, warnings bool, beforeStop func() error, reset bool) error {
	id := record.Runtime.ID
	var err error
	var players instancePlayers
	if (action == "stop" || action == "restart") && state.State == "running" {
		players, err = b.interruptionPlayers(ctx, record, warnings, true)
		if err != nil {
			if reset {
				var confirmation *instancePlayersConfirmation
				if errors.As(err, &confirmation) {
					return resetVerification(resetPlayersConfirmation, id)
				}
				return resetVerification(resetPlayers, id)
			}
			return err
		}
		if beforeStop != nil {
			if err = beforeStop(); err != nil {
				return err
			}
			if players.Online == 0 {
				players, err = b.interruptionPlayers(ctx, record, warnings, false)
				if err != nil {
					return err
				}
			}
		}
	}
	// Reservation validation is needed before startup, not to refuse a safe
	// graceful stop that can reduce an existing resource overcommit.
	if action != "stop" {
		snapshot, _, _, err := b.snapshot(ctx)
		if err != nil {
			return err
		}
		records, err := b.records()
		if err != nil {
			return err
		}
		for _, r := range records {
			pending, err := b.pending(r.Runtime.ID)
			if err != nil || pending {
				return errInstanceRecovery
			}
		}
		if _, err = b.render(snapshot, records); err != nil {
			return err
		}
		if err = b.admitMemory(ctx, snapshot.TotalMemoryMiB, records, record.Runtime, false); err != nil {
			return err
		}
	}
	unit := "minecraft-" + id + ".service"
	if action == "stop" || action == "restart" {
		switch state.State {
		case "running":
			if players.Online > 0 {
				if err = b.announceShutdown(ctx, id); err != nil {
					return err
				}
				if beforeStop != nil {
					if err = beforeStop(); err != nil {
						return err
					}
				}
			}
			if err = b.stopGracefullyWithRecovery(ctx, id, beforeStop == nil); err != nil {
				return err
			}
			stopped, err := b.observeShutdown(ctx, id)
			if err != nil || stopped.State != "stopped" {
				return instanceRuntimeFailure("Instance graceful shutdown could not be confirmed.")
			}
		case "failed":
			nativeBedrock := record.Runtime.Software == "bedrock"
			if !(nativeBedrock && state.inactiveFailure) {
				if err = b.normalizeStoppedFailureWithExit(ctx, state, nativeBedrock); err != nil {
					return err
				}
			}
		case "stopped":
		default:
			return instanceRuntimeFailure("Instance player presence cannot be safely determined in its current state.")
		}
		if action == "stop" {
			return nil
		}
	} else if state.State == "running" {
		return nil
	} else if state.State != "stopped" && !state.resettableFailure && !state.inactiveFailure {
		return instanceRuntimeFailure("Instance cannot be started in its current state.")
	}
	if record.Runtime.Software == "bedrock" {
		// The lifecycle request owns maintenance. Restart reaches here only
		// after player checks and confirmed graceful shutdown.
		if err := b.repairCommittedBedrockBooleans(ctx, record); err != nil {
			return err
		}
		ports, e := holdNativeBedrock(record.Runtime)
		if e != nil {
			return e
		}
		closeBedrockPorts(ports)
	}
	if !record.NetworkMember && record.Runtime.BedrockEnabled {
		heldUDP, e := instanceHoldCrossplayPort(record.Runtime.BedrockPort)
		if e != nil {
			return e
		}
		heldUDP.Close()
	}
	if record.NetworkMember {
		_, err = b.command(ctx, "systemctl", "--no-block", "start", "--", unit)
		return err
	}
	// A stopped instance's reservation does not prove the host port is still free.
	held, err := instanceHoldPort(instanceSignalingPort(record.Runtime))
	if err != nil {
		return err
	}
	for _, l := range held {
		l.Close()
	}
	if _, err = b.command(ctx, "systemctl", "--no-block", "start", "--", unit); err != nil {
		return instanceRuntimeFailure("Instance start request failed.")
	}
	return nil
}

func (b *instanceRuntimeBackend) interruptionPlayers(ctx context.Context, record instanceRuntimeRecord, warnings, waitForJava bool) (instancePlayers, error) {
	id := record.Runtime.ID
	var players instancePlayers
	var raw []byte
	var err error
	if record.Runtime.Software == "bedrock" {
		players, err = b.players(ctx, id)
	} else if waitForJava {
		players, raw, err = b.waitForJavaPlayersForInterruption(ctx, id)
	} else {
		raw, err = b.rcon(ctx, id, "list")
		if err == nil {
			players, err = parseInstancePlayers(id, raw)
		}
	}
	if err != nil {
		return players, err
	}
	if players.State != "online" {
		return players, instanceRuntimeFailure("Player presence cannot be verified; the instance was not interrupted.")
	}
	if players.Online > 0 && !warnings {
		confirmation := &instancePlayersConfirmation{Players: players}
		if record.Runtime.Software != "bedrock" {
			names := instancePlayerListPattern.FindStringSubmatch(normalizeInstanceJavaPlayerList(raw))[3]
			confirmation.Names = strings.Split(names, ", ")
		}
		return players, confirmation
	}
	return players, nil
}
func instanceExitOne(err error) bool {
	var exit interface{ ExitCode() int }
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
func (b *instanceRuntimeBackend) queryFirewall(ctx context.Context, r instanceFirewallRule) (bool, error) {
	args := []string{"--zone=" + r.Zone}
	if r.Permanent {
		args = append(args, "--permanent")
	}
	args = append(args, "--query-port="+strconv.Itoa(r.Port)+"/"+r.protocol())
	output, err := b.command(ctx, "firewall-cmd", args...)
	value := strings.TrimSpace(string(output))
	if err == nil && value == "yes" {
		return true, nil
	}
	if instanceExitOne(err) && value == "no" {
		return false, nil
	}
	return false, instanceRuntimeFailure("Instance firewall state is unavailable.")
}
func (b *instanceRuntimeBackend) planFirewall(ctx context.Context, old, next instanceRuntimeRecord) ([]instanceFirewallChange, []instanceFirewallRule, error) {
	changes := []instanceFirewallChange{}
	owned := []instanceFirewallRule{}
	if next.Runtime.MatrixFixture {
		if len(old.Firewall) != 0 || len(next.Firewall) != 0 {
			return nil, nil, errInstanceRecovery
		}
		return changes, slices.Clone(old.Firewall), nil
	}
	output, err := b.command(ctx, "firewall-cmd", "--get-default-zone")
	zone := strings.TrimSpace(string(output))
	if err != nil || !instanceFirewallZonePattern.MatchString(zone) {
		return nil, nil, instanceRuntimeFailure("Instance firewall zone is unavailable.")
	}
	desired := []instanceFirewallRule{}
	for _, permanent := range []bool{true, false} {
		if next.NetworkMember {
			continue
		}
		if next.Runtime.Software == "bedrock" {
			desired = append(desired, nativeBedrockRules(next.Runtime, zone, permanent)...)
		} else {
			desired = append(desired, instanceFirewallRule{Zone: zone, Port: next.Runtime.JavaPort, Permanent: permanent})
		}
		if next.Runtime.BedrockEnabled {
			desired = append(desired, instanceFirewallRule{Zone: zone, Port: next.Runtime.BedrockPort, Permanent: permanent, Protocol: "tcp"}, instanceFirewallRule{Zone: zone, Port: next.Runtime.BedrockPort, Permanent: permanent, Protocol: "udp"})
		}
	}
	for _, rule := range old.Firewall {
		if !next.NetworkMember && instanceRuleForRuntime(rule, next.Runtime) {
			owned = append(owned, rule)
			continue
		}
		present, err := b.queryFirewall(ctx, rule)
		if err != nil {
			return nil, nil, err
		}
		if present {
			changes = append(changes, instanceFirewallChange{Rule: rule, Add: false})
		}
	}
	for _, rule := range desired {
		present, err := b.queryFirewall(ctx, rule)
		if err != nil {
			return nil, nil, err
		}
		if !present {
			changes = append(changes, instanceFirewallChange{Rule: rule, Add: true})
			if !instanceRuleContains(owned, rule) {
				owned = append(owned, rule)
			}
		}
	}
	// Keep the exact committed encoding when ownership was and remains empty.
	if len(old.Firewall) == 0 && len(owned) == 0 {
		owned = slices.Clone(old.Firewall)
	}
	return changes, owned, nil
}
func instanceRuleContains(rules []instanceFirewallRule, rule instanceFirewallRule) bool {
	for _, r := range rules {
		if r.Zone == rule.Zone && r.Port == rule.Port && r.Permanent == rule.Permanent && r.protocol() == rule.protocol() {
			return true
		}
	}
	return false
}
func (b *instanceRuntimeBackend) changeFirewall(ctx context.Context, c instanceFirewallChange) error {
	present, err := b.queryFirewall(ctx, c.Rule)
	if err != nil {
		return err
	}
	if present == c.Add {
		return nil
	}
	args := []string{"--zone=" + c.Rule.Zone}
	if c.Rule.Permanent {
		args = append(args, "--permanent")
	}
	action := "--remove-port="
	if c.Add {
		action = "--add-port="
	}
	args = append(args, action+strconv.Itoa(c.Rule.Port)+"/"+c.Rule.protocol())
	if _, err = b.command(ctx, "firewall-cmd", args...); err != nil {
		return instanceRuntimeFailure("Instance firewall update failed.")
	}
	present, err = b.queryFirewall(ctx, c.Rule)
	if err != nil || present != c.Add {
		return instanceRuntimeFailure("Instance firewall update could not be verified.")
	}
	return nil
}

// Creation leaves a complete configured reservation even if activation fails.
// Retrying apply uses this immutable ID rather than allocating another world.
func (b *instanceRuntimeBackend) create(ctx context.Context, c minecraftInstanceRuntimeConfig, name string, snapshot minecraftInstanceRuntimeContext) (string, error) {
	return b.createTracked(ctx, c, name, snapshot, nil)
}

// Setup records the generated identity before registration. Both entry points
// use exactly the same validation, publication and activation transaction.
func (b *instanceRuntimeBackend) createTracked(ctx context.Context, c minecraftInstanceRuntimeConfig, name string, snapshot minecraftInstanceRuntimeContext, track func(instanceRuntimeRecord) error) (string, error) {
	c.ID = ""
	return b.createTrackedCandidate(ctx, c, name, snapshot, track)
}

func (b *instanceRuntimeBackend) createTrackedCandidate(ctx context.Context, c minecraftInstanceRuntimeConfig, name string, snapshot minecraftInstanceRuntimeContext, track func(instanceRuntimeRecord) error) (_ string, result error) {
	stage := matrixFixtureOwnership
	if c.MatrixFixture {
		defer func() { result = wrapSwitchMatrixFixtureError(stage, result) }()
	}
	if err := b.requireNoStartOver(); err != nil {
		return "", err
	}
	if _, err := validateInstanceName(name); err != nil {
		return "", err
	}
	registry, err := b.identities().openDirectory(true)
	if err != nil {
		return "", err
	}
	registry.Close()
	records, err := b.records()
	if err != nil {
		return "", err
	}
	for _, r := range records {
		p, err := b.pending(r.Runtime.ID)
		if err != nil || p {
			return "", errInstanceRecovery
		}
	}
	stage = matrixFixtureConfiguration
	if len(records) > 0 {
		if _, err = b.render(snapshot, records); err != nil {
			return "", err
		}
	}
	if c.ID == "" {
		var entropy [6]byte
		if _, err = io.ReadFull(rand.Reader, entropy[:]); err != nil {
			return "", err
		}
		c.ID = "jv-" + hex.EncodeToString(entropy[:])
	} else if track == nil || !instanceIDPattern.MatchString(c.ID) {
		return "", errInstanceID
	}
	if c.Software == "bedrock" {
		name = strings.TrimSpace(name)
		if name == "" {
			instances, e := b.identities().listInstances("")
			if e != nil {
				return "", e
			}
			name = generatedInstanceName(instances, c.ID, c.Software)
		}
		c.MOTD = name
	}
	next := instanceRuntimeRecord{SchemaVersion: 1, Runtime: c, Storage: instanceStorageFor(snapshot, c.ID), Backups: instanceBackupsFor(snapshot, c.ID), Firewall: []instanceFirewallRule{}}
	if err = b.selectTranslation(ctx, instanceRuntimeRecord{}, &next); err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, translationSelectionKey{}, next.Runtime)
	c = next.Runtime
	candidates := instanceReplaceRecord(records, next)
	if c.StartOnBoot {
		if err = b.admitMemory(ctx, snapshot.TotalMemoryMiB, candidates, c, true); err != nil {
			return "", err
		}
	}
	if _, err = b.renderCandidate(snapshot, candidates, c.ID); err != nil {
		return "", err
	}
	stage = matrixFixtureStorage
	if err = b.storage(ctx, "preflight-new", next); err != nil {
		return "", err
	}
	stage = matrixFixtureSoftware
	if c.Software == "bedrock" {
		if err = b.validateNewNativeBedrock(ctx, c); err != nil {
			return "", err
		}
		if _, err = b.command(ctx, instanceRuntimeHelper, "bedrock-release", c.Version); err != nil {
			return "", instanceRuntimeFailure("The exact official Bedrock release could not be verified")
		}
	}
	if err = b.validateSoftwareSelection(ctx, c, next.standaloneSelection(ctx)); err != nil {
		return "", err
	}
	stage = matrixFixturePorts
	if c.Software == "bedrock" {
		ports, e := holdNativeBedrock(c)
		if e != nil {
			return "", e
		}
		closeBedrockPorts(ports)
	}
	held, err := instanceHoldPort(instanceSignalingPort(c))
	if err != nil {
		return "", err
	}
	for _, l := range held {
		l.Close()
	}
	stage = matrixFixtureOwnership
	if track != nil {
		if err = track(next); err != nil {
			return "", err
		}
	}
	registered, err := b.identities().registerLogicalInstance(strings.TrimPrefix(c.ID, "jv-"), true, c.Software, name, "")
	if err != nil {
		return "", err
	}
	id := registered.ID
	stage = matrixFixturePublication
	root, err := b.privateDirectory(b.root, true)
	if err != nil {
		return id, instanceRuntimeFailure("Instance was registered but runtime configuration could not be persisted.")
	}
	root.Close()
	dir, _, _ := b.paths(id)
	f, err := b.privateDirectory(dir, true)
	if err != nil {
		return id, err
	}
	f.Close()
	if err = b.writeJSON(filepath.Join(dir, "config.json"), next, false); err != nil {
		return id, err
	}
	ctx = context.WithValue(ctx, instanceCreateSoftwareProofKey{}, c)
	if err = b.apply(ctx, next, candidates, snapshot); err != nil {
		return id, err
	}
	return id, nil
}

const networkManagedStopMessage = "This server is managed by Minecraft Network. Remove it from Network or disable Minecraft Network before stopping it."

// Public lifecycle protection deliberately leaves maintenance Stop callers intact.
func (b *instanceRuntimeBackend) publicActionWithWarnings(ctx context.Context, id, action string, warnings bool) error {
	if action == "stop" {
		record, err := b.readRecord(id)
		if err != nil {
			return err
		}
		network, err := networkRead(b)
		if err != nil {
			return err
		}
		if network.Config.Enabled && record.NetworkMember {
			return instanceRuntimeFailure(networkManagedStopMessage)
		}
	}
	return b.actionWithWarnings(ctx, id, action, warnings)
}

func networkProtectBootPreference(record instanceRuntimeRecord, requested bool) error {
	if record.NetworkMember && requested != record.Runtime.StartOnBoot {
		return instanceRuntimeFailure("Start on Boot is managed by Minecraft Network. Remove this server from Network or disable Minecraft Network before changing its standalone boot preference.")
	}
	return nil
}
