package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const runtimeJournalEntries = 60
const runtimeJournalBytes = 96 * 1024
const runtimeNativeOutputLimit = 2 * 1024 * 1024

const runtimeRestartMessage = "5eb03494b6584870a536b337290809b3"
const runtimeExitMessage = "98e322203f7a4ed290d09fe03c09fe15"

var errRuntimeJournal = errors.New("runtime journal unavailable")

// Some provider authentication URLs carry login material in the path rather
// than in a field named token. Keep those URLs and common opaque credentials out
// before applying the existing support-report redactor.
var runtimeJournalURL = regexp.MustCompile(`(?i)https?://\S+`)
var runtimePrivateJournalPattern = regexp.MustCompile(`(?i)\bBearer[[:space:]]+|\b(?:(?:setup|private|preshared|access|session)[ _-]?key|login[ _-]?code|passwd)\b|tskey-[a-z0-9_-]+|-----BEGIN [A-Z ]*PRIVATE KEY-----|\b[0-9]{6,12}:[a-z0-9_-]{25,}\b|\beyJ[a-z0-9_-]+\.eyJ[a-z0-9_-]+\.[a-z0-9_-]+\b`)

var runtimeCursorPattern = regexp.MustCompile(`^s=[0-9a-f]+;i=[0-9a-f]+;b=[0-9a-f]+;m=[0-9a-f]+;t=[0-9a-f]+;x=[0-9a-f]+$`)

func validRuntimeCursor(cursor string) bool {
	return len(cursor) <= 256 && runtimeCursorPattern.MatchString(cursor)
}

type runtimeJournalEntry struct {
	Cursor    string    `json:"cursor"`
	Timestamp time.Time `json:"timestamp"`
	Message   string    `json:"message,omitempty"`
	Priority  string    `json:"priority,omitempty"`
	Omitted   bool      `json:"omitted,omitempty"`
}

type runtimeJournal struct {
	Entries     []runtimeJournalEntry `json:"entries"`
	Cursor      string                `json:"cursor,omitempty"`
	Unavailable bool                  `json:"unavailable,omitempty"`
	Limited     bool                  `json:"limited,omitempty"`
	Gap         bool                  `json:"gap,omitempty"`
	More        bool                  `json:"more,omitempty"`
}

type nativeRuntimeJournalEntry struct {
	Cursor     string          `json:"__CURSOR"`
	Realtime   string          `json:"__REALTIME_TIMESTAMP"`
	Message    json.RawMessage `json:"MESSAGE"`
	Priority   json.RawMessage `json:"PRIORITY"`
	Unit       string          `json:"UNIT"`
	Restarts   string          `json:"N_RESTARTS"`
	ExitCode   string          `json:"EXIT_CODE"`
	ExitStatus string          `json:"EXIT_STATUS"`
}

type runtimeCommandOutput struct {
	bytes.Buffer
	overflow bool
}

func (b *runtimeCommandOutput) Write(p []byte) (int, error) {
	size := len(p)
	if available := runtimeNativeOutputLimit - b.Len(); size > available {
		p = p[:available]
		b.overflow = true
	}
	_, _ = b.Buffer.Write(p)
	return size, nil
}

var runRuntimeNative = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.WaitDelay = 250 * time.Millisecond
	var stdout runtimeCommandOutput
	var stderr failedUnitOutput
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if stdout.overflow {
		return nil, errors.New("runtime probe output limit")
	}
	if err == nil && name == "journalctl" && stderr.Len() != 0 {
		return nil, errRuntimeJournal
	}
	return stdout.Bytes(), err
}

func runtimeJournalRead(ctx context.Context, args ...string) ([]nativeRuntimeJournalEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	flags := []string{"--boot=0", "--no-pager", "--output=json"}
	data, err := runRuntimeNative(ctx, "journalctl", append(flags, args...)...)
	if err != nil || len(data) > runtimeNativeOutputLimit {
		return nil, errRuntimeJournal
	}
	var result []nativeRuntimeJournalEntry
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 4096), 64*1024)
	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 || bytes.Equal(line, []byte("-- No entries --")) {
			continue
		}
		var row nativeRuntimeJournalEntry
		if json.Unmarshal(lines.Bytes(), &row) != nil || !validRuntimeCursor(row.Cursor) {
			return nil, errRuntimeJournal
		}
		result = append(result, row)
	}
	if lines.Err() != nil {
		return nil, errRuntimeJournal
	}
	return result, nil
}

func runtimeJournalMatches(target runtimeService) []string {
	// The manager records lifecycle events with UNIT. conmon supplies the
	// stable container name across recreated container IDs. Its trusted
	// process attribution excludes similarly tagged application messages.
	args := []string{"_SYSTEMD_UNIT=" + target.unit, "+", "_PID=1", "UNIT=" + target.unit}
	if target.container != "" && (target.InstanceID == "" || target.config != nil) {
		args = append(args, "+", "_UID=0", "_COMM=conmon", "CONTAINER_NAME="+target.container)
	}
	return args
}

func readRuntimeJournal(ctx context.Context, target runtimeService, cursor string) runtimeJournal {
	args := []string{"--output-fields=MESSAGE,PRIORITY"}
	matches := runtimeJournalMatches(target)
	read := func(options ...string) ([]nativeRuntimeJournalEntry, error) {
		return runtimeJournalRead(ctx, append(append(append([]string{}, args...), options...), matches...)...)
	}
	result := runtimeJournal{Entries: []runtimeJournalEntry{}, Cursor: cursor}
	var rows []nativeRuntimeJournalEntry
	var err error
	if cursor != "" {
		// Seek inclusively and require the exact anchor. A cursor can locate a
		// nearby surviving record after rotation, which alone cannot prove continuity.
		rows, err = read("--cursor="+cursor, "--lines=+"+strconv.Itoa(runtimeJournalEntries+2))
		if err == nil && len(rows) != 0 && rows[0].Cursor == cursor {
			rows = rows[1:]
		} else {
			result.Gap = true
		}
	}
	if cursor == "" || result.Gap {
		rows, err = read("--lines=" + strconv.Itoa(runtimeJournalEntries+1))
		if err == nil {
			result.Cursor = ""
			if len(rows) > runtimeJournalEntries {
				rows = rows[len(rows)-runtimeJournalEntries:]
				result.Limited = true
			}
		}
	}
	if err != nil {
		result.Unavailable = true
		result.Gap = false
		return result
	}

	secret := ""
	if target.config != nil {
		secret = target.config.Runtime.RCONPassword
	}
	remaining := runtimeJournalBytes
	seen := map[string]bool{cursor: !result.Gap}
	for _, row := range rows {
		if seen[row.Cursor] {
			continue
		}
		if len(result.Entries) == runtimeJournalEntries {
			result.More = true
			break
		}
		seen[row.Cursor] = true
		entry := runtimeJournalEntry{Cursor: row.Cursor, Timestamp: runtimeJournalTime(row.Realtime)}
		var message string
		// journalctl encodes overlong fields as null and binary values as arrays.
		if json.Unmarshal(row.Message, &message) != nil || string(row.Message) == "null" || len(message) > supportLineLimit {
			entry.Omitted, result.Limited = true, true
		} else {
			entry.Message = sanitizeRuntimeJournalMessage(message, secret)
		}
		var priority string
		if json.Unmarshal(row.Priority, &priority) == nil && len(priority) == 1 && priority[0] >= '0' && priority[0] <= '7' {
			entry.Priority = priority
		}
		size := len(entry.Message) + 512
		if size > remaining {
			result.More = true
			break
		}
		remaining -= size
		result.Entries = append(result.Entries, entry)
		result.Cursor = row.Cursor
	}
	if result.More && (cursor == "" || result.Gap) {
		// The first page already selected the recent tail. Report that its
		// byte budget held back more entries until the following cursor read.
		result.Limited = true
	}
	return result
}

func sanitizeRuntimeJournalMessage(message, secret string) string {
	if runtimePrivateJournalPattern.MatchString(message) {
		return "<sensitive diagnostic detail redacted>"
	}
	return runtimeSafeText(runtimeJournalURL.ReplaceAllString(message, "<URL-REDACTED>"), secret)
}

type runtimeRestartEvent struct {
	count int
	at    time.Time
}

func runtimeJournalTime(value string) time.Time {
	micros, err := strconv.ParseInt(value, 10, 64)
	if err != nil || micros <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(micros).UTC()
}

func readRuntimeRestarts(ctx context.Context, targets []runtimeService) map[string][]runtimeRestartEvent {
	result := make(map[string][]runtimeRestartEvent)
	if len(targets) == 0 {
		return result
	}
	// Match exact service identities. Limit argv even on large inventories.
	for start := 0; start < len(targets) && ctx.Err() == nil; start += 100 {
		args := []string{"--since=-5min", "--lines=256", "--output-fields=UNIT,N_RESTARTS,MESSAGE", "_PID=1", "MESSAGE_ID=" + runtimeRestartMessage}
		units := make(map[string]bool)
		for _, target := range targets[start:min(start+100, len(targets))] {
			units[target.unit] = true
			args = append(args, "UNIT="+target.unit)
		}
		rows, err := runtimeJournalRead(ctx, args...)
		if err != nil {
			continue
		}
		for _, row := range rows {
			count, err := strconv.Atoi(row.Restarts)
			at := runtimeJournalTime(row.Realtime)
			if err == nil && count > 0 && !at.IsZero() && units[row.Unit] && !bytes.Contains(row.Message, []byte("immediately on client request")) {
				result[row.Unit] = append(result[row.Unit], runtimeRestartEvent{count: count, at: at})
			}
		}
	}
	return result
}

func runtimeVersionMessage(row nativeRuntimeJournalEntry, secret string) string {
	var message string
	if json.Unmarshal(row.Message, &message) != nil || len(message) > supportLineLimit ||
		(secret != "" && strings.Contains(message, secret)) || (supportSensitivePattern.MatchString(message) || runtimePrivateJournalPattern.MatchString(message)) {
		return ""
	}
	return strings.TrimSpace(message)
}

// ExecMainStatus can be cleared when an automatic restart enters startup.
// Retained PID 1 records can still supply the previous main process exit.
func addRuntimeJournalExit(ctx context.Context, target runtimeService) {
	if target.Metadata["last_exit_status"] != "" {
		return
	}
	rows, err := runtimeJournalRead(ctx, "--lines=1", "--output-fields=EXIT_CODE,EXIT_STATUS",
		"--grep=Main process exited", "_PID=1", "UNIT="+target.unit, "MESSAGE_ID="+runtimeExitMessage)
	if err != nil || len(rows) != 1 {
		return
	}
	row := rows[0]
	reason := map[string]string{"exited": "exited", "killed": "signaled", "dumped": "core_dumped"}[row.ExitCode]
	code, err := strconv.ParseUint(row.ExitStatus, 10, 8)
	if err != nil || reason == "" {
		return
	}
	target.Metadata["last_exit_status"] = strconv.FormatUint(code, 10)
	target.Metadata["exit_reason"] = reason
	if target.Metadata["termination"] == "" {
		if at := runtimeJournalTime(row.Realtime); !at.IsZero() {
			target.Metadata["termination"] = at.Format(time.RFC3339Nano)
		}
	}
}
