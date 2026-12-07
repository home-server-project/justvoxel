package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/home-server-project/justvoxel/management/internal/systemauth"
)

func TestSecurityBootstrapCommandHasNoPasswordOutput(t *testing.T) {
	// Bootstrap has no credential result for any caller, including serve.
	var _ func() error = bootstrap
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	// Guard the command without running bootstrap against live appliance state.
	_, command, found := strings.Cut(string(source), "\tcase \"bootstrap\":\n")
	if !found {
		t.Fatal("bootstrap command is missing")
	}
	command, _, found = strings.Cut(command, "\n\tcase ")
	want := `if err := bootstrap(); err != nil {
			fatal("bootstrap: %v", err)
		}`
	if !found || strings.TrimSpace(command) != want {
		t.Fatal("bootstrap must only initialize state and report errors")
	}
}

func withAuthTestDependencies(t *testing.T) {
	t.Helper()
	oldReadMode := readAuthMode
	oldWriteMode := writeAuthMode
	oldWriteSeparate := writeSeparateAdmin
	oldVerifySeparate := verifySeparateAdmin
	oldSystemAuth := systemAuthenticate
	oldSystemChange := systemChangePassword
	oldSystemValidate := systemValidatePass
	oldSystemPolicy := systemPasswordPolicy
	t.Cleanup(func() {
		readAuthMode = oldReadMode
		writeAuthMode = oldWriteMode
		writeSeparateAdmin = oldWriteSeparate
		verifySeparateAdmin = oldVerifySeparate
		systemAuthenticate = oldSystemAuth
		systemChangePassword = oldSystemChange
		systemValidatePass = oldSystemValidate
		systemPasswordPolicy = oldSystemPolicy
	})
}

func administratorSession(now time.Time) session {
	return session{
		Username:   systemAdminUsername,
		Role:       roleAdministrator,
		AuthSource: authSourceSystem,
		Created:    now,
		LastSeen:   now,
	}
}

func TestSystemLoginUsesVoxelPAMCredential(t *testing.T) {
	withAuthTestDependencies(t)
	readAuthMode = func() (authMode, error) { return authModeSystem, nil }
	systemAuthenticate = func(username, password string) (systemauth.AuthResult, error) {
		if username == "voxel" && password == "system-secret" {
			return systemauth.AuthResult{}, nil
		}
		return systemauth.AuthResult{}, systemauth.ErrInvalidCredentials
	}

	s := &server{sessions: make(map[string]session)}
	good := httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewBufferString(`{"username":"voxel","password":"system-secret"}`))
	goodRR := httptest.NewRecorder()
	s.providerLogin(goodRR, good)
	if goodRR.Code != http.StatusOK {
		t.Fatalf("valid system credential returned %d: %s", goodRR.Code, goodRR.Body.String())
	}
	if !bytes.Contains(goodRR.Body.Bytes(), []byte(`"role":"administrator"`)) || !bytes.Contains(goodRR.Body.Bytes(), []byte(`"auth_source":"system"`)) {
		t.Fatalf("administrator identity metadata missing: %s", goodRR.Body.String())
	}

	for _, body := range []string{
		`{"username":"admin","password":"system-secret"}`,
		`{"username":"voxel","password":"wrong"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewBufferString(body))
		rr := httptest.NewRecorder()
		s.providerLogin(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("invalid credential returned %d: %s", rr.Code, rr.Body.String())
		}
	}
}

func TestSystemLoginPropagatesPasswordChangeRequired(t *testing.T) {
	withAuthTestDependencies(t)
	readAuthMode = func() (authMode, error) { return authModeSystem, nil }
	systemAuthenticate = func(username, password string) (systemauth.AuthResult, error) {
		return systemauth.AuthResult{PasswordChangeRequired: true}, nil
	}

	s := &server{sessions: make(map[string]session)}
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewBufferString(`{"username":"voxel","password":"bootstrap"}`))
	rr := httptest.NewRecorder()
	s.providerLogin(rr, req)
	if rr.Code != http.StatusOK || !bytes.Contains(rr.Body.Bytes(), []byte(`"must_change":true`)) {
		t.Fatalf("expired-password state not returned: %d %s", rr.Code, rr.Body.String())
	}
}

func TestSystemPasswordChangeInvalidatesSessions(t *testing.T) {
	withAuthTestDependencies(t)
	readAuthMode = func() (authMode, error) { return authModeSystem, nil }
	systemValidatePass = func(username, oldPassword, newPassword string) error { return nil }
	systemChangePassword = func(username, oldPassword, newPassword string) error {
		if username != systemAdminUsername || oldPassword != "old-secret" || newPassword != "new-secret" {
			t.Fatalf("unexpected password change arguments")
		}
		return nil
	}

	now := time.Now()
	active := administratorSession(now)
	active.MustChange = true
	s := &server{sessions: map[string]session{
		"active": active,
		"other":  administratorSession(now),
	}}
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/password", bytes.NewBufferString(`{"current_password":"old-secret","new_password":"new-secret"}`))
	req.Header.Set("Authorization", "Bearer active")
	rr := httptest.NewRecorder()
	s.providerChangePassword(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("password change returned %d: %s", rr.Code, rr.Body.String())
	}
	if len(s.sessions) != 0 {
		t.Fatal("sessions were not invalidated after password change")
	}
}

func TestSystemToSeparateModeSwitch(t *testing.T) {
	withAuthTestDependencies(t)
	mode := authModeSystem
	var separatePassword string
	readAuthMode = func() (authMode, error) { return mode, nil }
	writeAuthMode = func(next authMode) error { mode = next; return nil }
	writeSeparateAdmin = func(password string) error { separatePassword = password; return nil }
	systemAuthenticate = func(username, password string) (systemauth.AuthResult, error) {
		if username == "voxel" && password == "system-secret" {
			return systemauth.AuthResult{}, nil
		}
		return systemauth.AuthResult{}, systemauth.ErrInvalidCredentials
	}
	systemValidatePass = func(username, oldPassword, newPassword string) error { return nil }

	now := time.Now()
	s := &server{sessions: map[string]session{
		"active": administratorSession(now),
		"other":  administratorSession(now),
	}}
	body := `{"mode":"separate","system_password":"system-secret","new_web_password":"web-secret","confirm_web_password":"web-secret"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/mode", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer active")
	rr := httptest.NewRecorder()
	s.changeAuthMode(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("mode switch returned %d: %s", rr.Code, rr.Body.String())
	}
	if mode != authModeSeparate || separatePassword != "web-secret" {
		t.Fatalf("separate provider not created correctly: mode=%q password=%q", mode, separatePassword)
	}
	if len(s.sessions) != 0 {
		t.Fatal("sessions were not invalidated after mode change")
	}
}

func TestSeparateToSystemRequiresSystemCredential(t *testing.T) {
	withAuthTestDependencies(t)
	mode := authModeSeparate
	readAuthMode = func() (authMode, error) { return mode, nil }
	writeAuthMode = func(next authMode) error { mode = next; return nil }
	systemAuthenticate = func(username, password string) (systemauth.AuthResult, error) {
		if password != "system-secret" {
			return systemauth.AuthResult{}, systemauth.ErrInvalidCredentials
		}
		return systemauth.AuthResult{}, nil
	}

	newServer := func() *server {
		now := time.Now()
		return &server{sessions: map[string]session{"active": administratorSession(now)}}
	}

	s := newServer()
	bad := httptest.NewRequest(http.MethodPost, "/v1/auth/mode", bytes.NewBufferString(`{"mode":"system","system_password":"wrong"}`))
	bad.Header.Set("Authorization", "Bearer active")
	badRR := httptest.NewRecorder()
	s.changeAuthMode(badRR, bad)
	if badRR.Code != http.StatusUnauthorized || mode != authModeSeparate {
		t.Fatalf("bad system credential changed mode: %d mode=%q", badRR.Code, mode)
	}

	s = newServer()
	good := httptest.NewRequest(http.MethodPost, "/v1/auth/mode", bytes.NewBufferString(`{"mode":"system","system_password":"system-secret"}`))
	good.Header.Set("Authorization", "Bearer active")
	goodRR := httptest.NewRecorder()
	s.changeAuthMode(goodRR, good)
	if goodRR.Code != http.StatusOK || mode != authModeSystem {
		t.Fatalf("valid system credential did not restore system mode: %d mode=%q body=%s", goodRR.Code, mode, goodRR.Body.String())
	}
	if len(s.sessions) != 0 {
		t.Fatal("sessions were not invalidated after switching back to system mode")
	}
}

func TestSeparateModeIgnoresSystemCredentialForWebLogin(t *testing.T) {
	withAuthTestDependencies(t)
	readAuthMode = func() (authMode, error) { return authModeSeparate, nil }
	verifySeparateAdmin = func(username, password string) bool {
		return username == "voxel" && password == "web-secret"
	}
	systemAuthenticate = func(username, password string) (systemauth.AuthResult, error) {
		return systemauth.AuthResult{}, errors.New("system authentication should not be used in separate mode")
	}

	if _, err := authenticateAdministrator("voxel", "system-secret"); !errors.Is(err, systemauth.ErrInvalidCredentials) {
		t.Fatalf("system password unexpectedly authenticated in separate mode: %v", err)
	}
	if result, err := authenticateAdministrator("voxel", "web-secret"); err != nil || result.Mode != authModeSeparate {
		t.Fatalf("separate credential failed: result=%#v err=%v", result, err)
	}
}

func TestWebAccountsCannotChangePrimaryAuthentication(t *testing.T) {
	now := time.Now()
	s := &server{sessions: map[string]session{
		"operator": {
			Username:   "Ilya",
			Role:       roleOperator,
			AuthSource: authSourceWebUI,
			WebUserID:  1,
			Created:    now,
			LastSeen:   now,
		},
	}}

	for _, test := range []struct {
		path string
		call func(http.ResponseWriter, *http.Request)
	}{
		{path: "/v1/auth", call: s.authStatus},
		{path: "/v1/auth/password", call: s.providerChangePassword},
		{path: "/v1/auth/mode", call: s.changeAuthMode},
	} {
		for _, role := range []principalRole{roleOperator, roleViewer, roleWebUIAdmin} {
			actor := s.sessions["operator"]
			actor.Role = role
			s.sessions["operator"] = actor
			req := httptest.NewRequest(http.MethodPost, test.path, bytes.NewBufferString(`{}`))
			req.Header.Set("Authorization", "Bearer operator")
			rr := httptest.NewRecorder()
			test.call(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Fatalf("%s received %d for %s: %s", role, rr.Code, test.path, rr.Body.String())
			}
		}
	}
}
