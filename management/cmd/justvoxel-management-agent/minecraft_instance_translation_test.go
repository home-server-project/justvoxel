package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestTranslationRuntime(t *testing.T) {
	ctx := context.Background()
	f := newInstanceActivationFixture(t)
	b := f.backend
	id := f.configs[0].ID
	chosen := "native"
	stopped := false
	b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		switch cmd {
		case translationHelper:
			if len(args) != 4 || args[0] != "resolve" || args[1] != "fabric" {
				t.Fatal(args)
			}
			return []byte(chosen), nil
		case instanceRuntimeHelper:
			if args[0] == "crossplay" {
				t.Fatal("standalone activation repeated the legacy compatibility check")
			}
		case "systemctl":
			if strings.Join(args, " ") == "stop -- crossplay-"+id+".service" {
				stopped = true
				return nil, nil
			}
		case "env":
			output, err := f.command(ctx, cmd, args...)
			return append(output, []byte("\ncrossplay-"+id+"-network.service")...), err
		}
		return f.command(ctx, cmd, args...)
	}
	read := func() instanceRuntimeRecord {
		r, err := b.readRecord(id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	apply := func(c minecraftInstanceRuntimeConfig) error {
		records, err := b.records()
		if err != nil {
			return err
		}
		previous := read()
		next := previous
		next.Runtime = c
		return b.apply(ctx, previous, instanceReplaceRecord(records, next), f.snapshot)
	}
	c := read().Runtime
	c.Software, c.LoaderVersion, c.ImageTag, c.VersionPolicy = "fabric", "0.16.9", "java21", "pinned"
	port := instanceTestPort(t)
	c.BedrockEnabled, c.BedrockPort = true, port
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check := func(mode string) {
		t.Helper()
		r := read()
		if err := b.verifyLive(r); err != nil {
			t.Fatal(err)
		}
		if r.Runtime.Translation != mode {
			t.Fatal("unexpected commitment")
		}
		if r.Runtime.ContainerMemory != c.ContainerMemory || r.Runtime.JavaMemory != c.JavaMemory {
			t.Fatal("backend memory changed")
		}
		_, _, q := b.paths(id)
		backend, err := b.readPrivate(q)
		if err != nil {
			t.Fatal(err)
		}
		proxy, err := b.readPrivate(filepath.Join(b.quadlets, "crossplay-"+id+".container"))
		if mode == "" && !errors.Is(err, os.ErrNotExist) || mode != "" && err != nil {
			t.Fatal("unexpected gateway", err)
		}
		if bytes.Contains(proxy, []byte(":25568/")) || !bytes.Contains(backend, []byte(":25565/tcp")) {
			t.Fatal("Java publication")
		}
		for _, proto := range []string{"tcp", "udp"} {
			mapping := []byte("PublishPort=" + strconv.Itoa(port) + ":19132/" + proto)
			if bytes.Contains(backend, mapping) != (mode == "" && r.Runtime.BedrockEnabled) || bytes.Contains(proxy, mapping) != (mode != "") {
				t.Fatal("wrong owner", proto)
			}
			for _, permanent := range []bool{true, false} {
				if instanceRuleContains(r.Firewall, instanceFirewallRule{Zone: "public", Port: port, Protocol: proto, Permanent: permanent}) != r.Runtime.BedrockEnabled {
					t.Fatal("wrong firewall", proto)
				}
			}
		}
	}
	check("")
	chosen = strings.Repeat("a", 64)
	c.LoaderVersion = "0.16.10"
	f.failReload = 1
	if err := apply(c); err == nil {
		t.Fatal("reload failure accepted")
	}
	check("")
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check(chosen)
	f.states[id] = "failed"
	if err := b.failedTranslation(ctx, id); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check(chosen)
	c.JavaMemory = "1280M"
	f.failReload = 1
	if err := apply(c); err == nil {
		t.Fatal("failed resize committed")
	}
	c.JavaMemory = "1G"
	check(chosen)
	c.JavaMemory = "1280M"
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check(chosen)
	stopped = false
	c.BedrockPort, c.BedrockEnabled = 0, false
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Fatal("gateway not stopped")
	}
	check("")
	c.BedrockPort, c.BedrockEnabled = port, true
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check(chosen)
	chosen = "native"
	c.LoaderVersion = "0.16.11"
	if err := apply(c); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestTranslationGenerated(t *testing.T) {
	unit := "crossplay-jv-abcdef.service"
	if translationGenerated([]byte("ExecStartPost=/usr/bin/systemctl start "+unit), unit) || !translationGenerated([]byte("---"+unit+"---"), unit) {
		t.Fatal("generator heading not verified")
	}
}

func TestTranslationDelete(t *testing.T) {
	ctx := context.Background()
	d := newDeleteFixture(t)
	b := d.f.backend
	id := d.f.configs[0].ID
	r, err := b.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	c := &r.Runtime
	c.Software, c.VersionPolicy, c.LoaderVersion, c.ImageTag = "fabric", "pinned", "0.16.9", "java21"
	c.BedrockEnabled, c.BedrockPort, c.Translation = true, instanceTestPort(t), strings.Repeat("a", 64)
	files, err := b.render(d.f.snapshot, []instanceRuntimeRecord{r})
	if err != nil {
		t.Fatal(err)
	}
	dir, env, q := b.paths(id)
	r.EnvironmentSHA256, r.QuadletSHA256 = instanceHash(files[0].Environment), instanceHash(files[0].Quadlet)
	if err = b.writePrivate(env, files[0].Environment, true); err != nil {
		t.Fatal(err)
	}
	if err = b.writePrivate(q, files[0].Quadlet, true); err != nil {
		t.Fatal(err)
	}
	if err = b.publishTranslation(minecraftInstanceRuntimeConfig{ID: id}, *c, false); err != nil {
		t.Fatal(err)
	}
	if err = b.writeJSON(filepath.Join(dir, "config.json"), r, true); err != nil {
		t.Fatal(err)
	}
	base := b.command
	stopped := false
	b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == "systemctl" && strings.Join(args, " ") == "stop -- crossplay-"+id+".service" {
			stopped = true
			return nil, nil
		}
		return base(ctx, cmd, args...)
	}
	if err = b.deleteInstanceGracefully(ctx, id, "JV Paper", false); err != nil {
		t.Fatal(err)
	}
	if !stopped || !d.removed {
		t.Fatal("incomplete retirement")
	}
	for name := range files[0].Companions {
		if _, err = os.Lstat(b.companionPath(name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("orphan", name)
		}
	}
}

func TestTranslationQuadletGenerator(t *testing.T) {
	if os.Getenv("JV_VERIFY_QUADLET") != "1" {
		t.Skip("enabled by the translation integration verifier")
	}
	store, snapshot, configs := instanceRuntimeFixture(t)
	c := configs[0]
	c.Software, c.LoaderVersion, c.ImageTag, c.VersionPolicy = "fabric", "0.16.9", "java21", "pinned"
	c.BedrockEnabled, c.BedrockPort = true, 19132
	c.Translation = strings.Repeat("a", 64)
	files, err := store.renderInstanceRuntimes(snapshot, []minecraftInstanceRuntimeConfig{c})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	units := files[0].Companions
	units[files[0].ContainerName+".container"] = files[0].Quadlet
	for name, data := range units {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/usr/lib/systemd/system-generators/podman-system-generator", "--dryrun")
	cmd.Env = []string{"QUADLET_UNIT_DIRS=" + dir, "PATH=/usr/bin:/usr/sbin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	services := map[string]string{}
	unit := ""
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "---") {
			unit = strings.Trim(line, "- \t\r")
		} else {
			services[unit] += line + "\n"
		}
	}
	name := "crossplay-" + c.ID
	network := name + "-network.service"
	backend, gateway := services[files[0].UnitName], services[name+".service"]
	check := func(body string, patterns ...string) {
		t.Helper()
		for _, pattern := range patterns {
			if !regexp.MustCompile("(?m)" + pattern).MatchString(body) {
				t.Fatalf("missing %q in generated units\n%s", pattern, out)
			}
		}
	}
	check(services[network], "^ExecStart=.*network create .*"+name)
	for _, service := range []string{backend, gateway} {
		check(service, "^Slice="+translationSlice(c.ID)+"$", "^ExecStart=.*--cgroups[= ]split", "^Requires=.*"+network, "^After=.*"+network, "^ExecStart=.*--network[= ]"+name+"( |$)")
		if strings.Contains(service, "--network host") || strings.Contains(service, "--network=host") {
			t.Fatal("unexpected host networking")
		}
	}
	check(backend, "^ExecStartPre=.* discover "+c.ID, "^ExecStart=.*--network-alias[= ]backend", "^ExecStart=.*--memory[= ]"+c.ContainerMemory+"( |$)",
		"^ExecStart=.*--publish[= ]"+strconv.Itoa(c.JavaPort)+":25565/tcp")
	check(gateway, "^BindsTo="+files[0].UnitName, "^PartOf="+files[0].UnitName,
		"^ExecStartPre=.* gateway "+c.ID, "^ExecStartPost=.* ready "+c.ID)
	if strings.Contains(gateway, "-Xmx") || !bytes.Contains(files[0].Environment, []byte("MEMORY="+c.JavaMemory+"\n")) {
		t.Fatal("unexpected heap override")
	}
	for _, proto := range []string{"tcp", "udp"} {
		check(gateway, "^ExecStart=.*--publish[= ]"+strconv.Itoa(c.BedrockPort)+":19132/"+proto)
	}
	start := strings.Index(backend, "ExecStartPost=/usr/bin/systemctl start "+name+".service")
	commit := strings.Index(backend, "ExecStartPost="+translationHelper+" commit "+c.ID)
	if start < 0 || commit <= start || strings.Contains(gateway, "After="+files[0].UnitName) ||
		strings.Count(backend, "--publish") != 1 || strings.Count(gateway, "--publish") != 2 {
		t.Fatalf("incorrect activation order or port ownership\n%s", out)
	}
}

func TestTranslationSliceTransaction(t *testing.T) {
	store, _, configs := instanceRuntimeFixture(t)
	b := &instanceRuntimeBackend{store: store, quadlets: t.TempDir(), slices: t.TempDir()}
	c := configs[0]
	c.Software, c.BedrockEnabled, c.Translation = "fabric", true, strings.Repeat("a", 64)
	empty := minecraftInstanceRuntimeConfig{ID: c.ID}
	if translationSlice(c.ID) == translationSlice(configs[1].ID) || len(translationUnits(empty)) != 0 {
		t.Fatal("slice isolation")
	}
	publish := func(from, to minecraftInstanceRuntimeConfig, recovery bool) {
		t.Helper()
		if err := b.publishTranslation(from, to, recovery); err != nil {
			t.Fatal(err)
		}
	}
	publish(empty, c, false)
	path := filepath.Join(b.slices, translationSlice(c.ID))
	check := func(limit string) {
		t.Helper()
		data, err := b.readPrivate(path)
		if err != nil || !strings.Contains(string(data), "\nMemoryMax="+limit+"\n") {
			t.Fatal(err, string(data))
		}
	}
	check("2G")
	next := c
	next.ContainerMemory = "3072m"
	publish(c, next, false)
	check("3072M")
	publish(next, c, true)
	check("2G")
	if err := os.WriteFile(path, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.verifyTranslation(instanceRuntimeRecord{Runtime: c}) == nil || b.publishTranslation(c, empty, true) == nil {
		t.Fatal("foreign slice accepted")
	}
	if err := b.writePrivate(path, translationUnits(c)[translationSlice(c.ID)], true); err != nil {
		t.Fatal(err)
	}
	publish(c, empty, true)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphan slice")
	}
}
