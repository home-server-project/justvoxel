package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var playitNetherNetDir = "/etc/justvoxel/playit-nethernet"

const playitNetherNetTokenLimit = 4096

func validPlayitNetherNetPort(port int) bool {
	return port >= 1024 && port <= 65535
}

func validPlayitNetherNetToken(value string) bool {
	if len(value) < 8 || len(value) > playitNetherNetTokenLimit {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b < 0x21 || b > 0x7e || b == '\'' || b == '"' {
			return false
		}
	}
	return true
}

func playitNetherNetTokenPath(port int) string {
	return filepath.Join(playitNetherNetDir, strconv.Itoa(port)+".token")
}

func playitNetherNetConfiguredPorts() []int {
	info, err := os.Lstat(playitNetherNetDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	entries, err := os.ReadDir(playitNetherNetDir)
	if err != nil {
		return nil
	}
	ports := []int{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".token") {
			continue
		}
		portText := strings.TrimSuffix(name, ".token")
		port, err := strconv.Atoi(portText)
		if err != nil || !validPlayitNetherNetPort(port) || strconv.Itoa(port) != portText {
			continue
		}
		stat, err := os.Lstat(filepath.Join(playitNetherNetDir, name))
		if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > playitNetherNetTokenLimit {
			continue
		}
		ports = append(ports, port)
	}
	sort.Ints(ports)
	if len(ports) == 0 {
		return nil
	}
	return ports
}

func writePlayitNetherNetToken(port int, token string) error {
	if !validPlayitNetherNetPort(port) || !validPlayitNetherNetToken(token) {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(playitNetherNetDir, 0o700); err != nil {
		return err
	}
	dirInfo, err := os.Lstat(playitNetherNetDir)
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return os.ErrInvalid
	}
	target := playitNetherNetTokenPath(port)
	if existing, err := os.Lstat(target); err == nil {
		if !existing.Mode().IsRegular() {
			return os.ErrInvalid
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(playitNetherNetDir, ".playit-nxs-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(token); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func deletePlayitNetherNetToken(port int) error {
	if !validPlayitNetherNetPort(port) {
		return os.ErrInvalid
	}
	target := playitNetherNetTokenPath(port)
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	return os.Remove(target)
}

var playitNetherNetRestart = func(ctx context.Context, port int) []string {
	candidates := map[string]bool{}
	if instanceRuntimes != nil {
		if n, err := networkRead(instanceRuntimes); err == nil && n.Config.Enabled && n.Config.BedrockPort == port {
			candidates["justvoxel-velocity.service"] = true
		}
		if records, err := instanceRuntimes.records(); err == nil {
			for _, rec := range records {
				if rec.NetworkMember || !rec.Runtime.BedrockEnabled || rec.Runtime.BedrockPort != port {
					continue
				}
				unit := "minecraft-" + rec.Runtime.ID + ".service"
				if rec.Runtime.Translation != "" {
					unit = "crossplay-" + rec.Runtime.ID + ".service"
				}
				candidates[unit] = true
			}
		}
	}
	units := make([]string, 0, len(candidates))
	for unit := range candidates {
		units = append(units, unit)
	}
	sort.Strings(units)
	restarted := []string{}
	for _, unit := range units {
		if _, err := remoteSystemctl(ctx, "is-active", "--quiet", unit); err != nil {
			continue
		}
		if _, err := remoteSystemctl(ctx, "restart", unit); err == nil {
			restarted = append(restarted, unit)
		}
	}
	return restarted
}

func (s *server) networkPlayitNetherNet(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	var req struct {
		Action string `json:"action"`
		Port   int    `json:"port"`
		Token  string `json:"token,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		req.Token = ""
		return
	}
	token := req.Token
	req.Token = ""
	if req.Action != "save" && req.Action != "clear" {
		token = ""
		writeError(w, http.StatusBadRequest, "action must be save or clear")
		return
	}
	if !validPlayitNetherNetPort(req.Port) {
		token = ""
		writeError(w, http.StatusBadRequest, "port must be between 1024 and 65535")
		return
	}
	validToken := (req.Action == "save" && validPlayitNetherNetToken(token)) || (req.Action == "clear" && token == "")
	if !validToken {
		token = ""
		writeError(w, http.StatusBadRequest, "Enter a valid Playit NetherNet token.")
		return
	}

	playitSetup.operation.Lock()
	defer playitSetup.operation.Unlock()

	var err error
	if req.Action == "save" {
		err = writePlayitNetherNetToken(req.Port, token)
	} else {
		err = deletePlayitNetherNetToken(req.Port)
	}
	token = ""
	if s.store != nil {
		_ = s.store.recordAuditEvent(actor, "network_playit_nethernet_"+req.Action, "playit", err == nil, fmt.Sprintf("port=%d", req.Port))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Playit NetherNet token could not be updated.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	restarted := playitNetherNetRestart(ctx, req.Port)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"nethernet_ports": playitNetherNetConfiguredPorts(),
		"restarted":       restarted,
	})
}
