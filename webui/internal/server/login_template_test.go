package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestLoginTemplateUsesLocalLogo(t *testing.T) {
	app, err := New(newAuthFlowAPI(), Config{Version: "test", ManagementAPI: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	var rendered bytes.Buffer
	err = app.templates.ExecuteTemplate(&rendered, "login.html", map[string]string{
		"Title":         "Sign in",
		"Version":       "webui-test-version",
		"ManagementAPI": "api-test-version",
		"Message":       "Login message",
		"Error":         "Login error",
		"OAuthRequest":  "test-oauth-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	body := rendered.String()
	for _, want := range []string{
		`<h1 class="login-brand"><img src="/static/justvoxel-login-logo.png" alt="JustVoxel" width="2172" height="724"></h1>`,
		`Minecraft Server Appliance`,
		`<form method="post" action="/login">`,
		`name="username" autocomplete="username" required`,
		`type="password" name="password" autocomplete="current-password" required autofocus`,
		`<button type="submit">Sign in</button>`,
		`<script src="/static/app.js" defer></script>`,
		`<script src="/static/login-keyboard.js" defer></script>`,
		`<script src="/static/oauth-login.js" defer></script>`,
		`name="oauth_request" value="test-oauth-request"`,
		`<div class="notice">Login message</div>`,
		`<div class="alert">Login error</div>`,
		`WebUI webui-test-version · Management API api-test-version`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("login template missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`value="voxel"`,
		"Sign in as the JustVoxel administrator.",
		"<h1>JustVoxel</h1>",
		"justvoxel-iso",
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("login template contains unwanted branding %q", unwanted)
		}
	}
	if _, err := englishPresentationAsset("static/justvoxel-login-logo.png"); err != nil {
		t.Fatalf("local login logo is unavailable: %v", err)
	}
}

func TestTwoFactorLoginKeyboardTemplate(t *testing.T) {
	app, err := New(newAuthFlowAPI(), Config{Version: "test", ManagementAPI: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, recovery := range []bool{false, true} {
		var rendered bytes.Buffer
		err := app.templates.ExecuteTemplate(&rendered, "two-factor-login.html", twoFactorLoginData{
			Title: "Sign in", CSRF: "test-csrf", OAuthRequest: "test-oauth-request", Recovery: recovery,
		})
		if err != nil {
			t.Fatal(err)
		}
		body := rendered.String()
		for _, want := range []string{
			`<script src="/static/login-keyboard.js" defer></script>`,
			`<form method="post" action="/login/two-factor" autocomplete="off">`,
			`name="oauth_request" value="test-oauth-request"`,
			`name="csrf" value="test-csrf"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("two-factor template (recovery=%t) missing %q", recovery, want)
			}
		}
		if strings.Contains(body, "/static/app.js") {
			t.Error("two-factor template loads the workspace script")
		}
	}
}

func TestLoginKeyboardInBrowser(t *testing.T) {
	configured, explicit := os.LookupEnv("JUSTVOXEL_TEST_BROWSER")
	var browser string
	if explicit {
		path, err := exec.LookPath(configured)
		if err != nil {
			t.Fatalf("JUSTVOXEL_TEST_BROWSER=%q is unavailable: %v", configured, err)
		}
		browser = path
	} else {
		for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
			if path, err := exec.LookPath(name); err == nil {
				browser = path
				break
			}
		}
	}
	if browser == "" {
		if os.Getenv("JUSTVOXEL_REQUIRE_BROWSER") == "1" {
			t.Fatal("JUSTVOXEL_REQUIRE_BROWSER=1 requires Chromium or Google Chrome. Install one or set JUSTVOXEL_TEST_BROWSER to its executable.")
		}
		t.Skip("Chromium or Chrome is required to exercise native form validation")
	}

	version := "unavailable"
	runBrowser := func(t *testing.T, operation string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, browser, args...)
		cmd.Stderr = &stderr
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s failed for browser %q (version %q, timed out: %t): %v\nbrowser stderr:\n%s",
				operation, browser, version, ctx.Err() == context.DeadlineExceeded, err, stderr.String())
		}
		return output
	}
	version = strings.TrimSpace(string(runBrowser(t, "read browser version", "--version")))
	if version == "" {
		t.Fatalf("browser %q returned an empty version", browser)
	}
	t.Logf("Browser executable %q, version %q", browser, version)

	app, err := New(newAuthFlowAPI(), Config{Version: "test", ManagementAPI: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []struct {
		name, template, path string
		data                 any
	}{
		{"password", "login.html", "/login", pageData{Title: "Sign in"}},
		{"authenticator", "two-factor-login.html", twoFactorLoginPath, twoFactorLoginData{Title: "Sign in"}},
		{"recovery", "two-factor-login.html", twoFactorLoginPath, twoFactorLoginData{Title: "Sign in", Recovery: true}},
	} {
		t.Run(page.name, func(t *testing.T) {
			var rendered bytes.Buffer
			if err := app.templates.ExecuteTemplate(&rendered, page.template, page.data); err != nil {
				t.Fatal(err)
			}
			handler := app.Handler()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == page.path {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = io.WriteString(w, strings.Replace(rendered.String(), "</body>", loginKeyboardBrowserChecks+"</body>", 1))
					return
				}
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()

			output := runBrowser(t, "dump page DOM", "--headless", "--dump-dom",
				"--user-data-dir="+t.TempDir(), server.URL+page.path)
			const passed = `data-login-keyboard-result="passed"`
			if !bytes.Contains(output, []byte(passed)) {
				for _, line := range strings.Split(string(output), "\n") {
					if strings.HasPrefix(line, "<html ") {
						t.Fatalf("keyboard checks failed: %s", line)
					}
				}
				t.Fatal("browser did not report a keyboard check result")
			}
		})
	}
}

const loginKeyboardBrowserChecks = `<script>
document.addEventListener("DOMContentLoaded", () => {
  const report = document.documentElement.dataset;
  try {
    const assert = (condition, message) => {
      if (!condition) throw new Error(message);
    };
    const form = document.querySelector("main form");
    const fields = [...form.querySelectorAll("input[required]")];
    const button = form.querySelector("button[type=submit]");
    const submitAttempts = [];
    const invalidFields = [];
    form.addEventListener("invalid", event => invalidFields.push(event.target), true);
    form.addEventListener("submit", event => {
      submitAttempts.push({ canceled: event.defaultPrevented, submitter: event.submitter });
      event.preventDefault();
    });
    const press = (field, options = {}) => field.dispatchEvent(new KeyboardEvent("keydown", {
      key: "Enter", code: "Enter", bubbles: true, cancelable: true, ...options,
    }));
    const restorePage = () => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));

    assert(!press(fields[0]), "Enter should cancel implicit submission");
    assert(invalidFields.length === fields.length && submitAttempts.length === 0,
      "Enter should invoke the browser's required-field validation");
    if (fields[0].pattern) {
      fields[0].value = "123";
      assert(!press(fields[0]) && invalidFields.length === 2 && submitAttempts.length === 0,
        "authenticator code should retain pattern validation");
    }
    fields.forEach(field => { field.value = field.pattern ? "123456" : "test-value"; });
    assert(press(fields[0], { isComposing: true }), "IME Enter should stay available");
    assert(press(fields[0], { keyCode: 229 }), "legacy IME Enter should stay available");
    assert(press(form.querySelector("[data-language-open]")), "language button should keep native keyboard behavior");
    assert(!press(fields[0], { repeat: true }) && submitAttempts.length === 0,
      "held Enter should never submit");
    assert(!press(fields[0]), "regular Enter should be handled");
    assert(submitAttempts.length === 1 && !submitAttempts[0].canceled && submitAttempts[0].submitter === button,
      "regular Enter should submit through the existing button");
    press(fields[0], { code: "NumpadEnter" });
    assert(submitAttempts.length === 1, "a second Enter should not request another submission");
    button.click();
    assert(submitAttempts.length === 2 && submitAttempts[1].canceled,
      "clicking during submission should not send a duplicate");

    const keypadField = fields.at(-1);
    if (keypadField.name === "password") {
      form.querySelector(".password-reveal-button").click();
      assert(keypadField.type === "text", "password should be visible for the keypad attempt");
    }
    restorePage();
    assert(!press(keypadField, { code: "NumpadEnter" }), "keypad Enter should be handled");
    assert(submitAttempts.length === 3 && !submitAttempts[2].canceled, "keypad Enter should submit");
    restorePage();
    button.click();
    assert(submitAttempts.length === 4 && !submitAttempts[3].canceled, "mouse submission should work");
    report.loginKeyboardResult = "passed";
  } catch (error) {
    report.loginKeyboardResult = error.message;
  }
}, { once: true });
</script>`
