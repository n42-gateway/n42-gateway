/*
Copyright 2026 The N42 Gateway Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package webhook

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCfg = `global
    maxconn 100
defaults
    timeout client 1s
backend default_app_8080
    mode http
    bogus-keyword 1
backend team-a_app_8080
    mode http
    other-bogus 2
`

func readTestCfg(name string) ([]byte, error) {
	if name == "/etc/haproxy/haproxy.cfg" {
		return []byte(testCfg), nil
	}
	return nil, errors.New("not found")
}

type fileSpy struct {
	files map[string]string
	read  []string
}

func (s *fileSpy) ReadFile(name string) ([]byte, error) {
	s.read = append(s.read, name)
	if content, found := s.files[name]; found {
		return []byte(content), nil
	}
	return nil, errors.New("not found")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(content)
}

func sources(backendID string) []string {
	switch backendID {
	case "default_app_8080":
		return []string{"Ingress default/app"}
	case "team-a_app_8080":
		return []string{"Ingress team-a/app"}
	}
	return nil
}

func alert(line int, msg string) string {
	return fmt.Sprintf("[ALERT]    (1) : config : parsing [/etc/haproxy/haproxy.cfg:%d] : %s\n", line, msg)
}

const summary = "[ALERT]    (1) : config : Error(s) found in configuration file : /etc/haproxy/haproxy.cfg\n" +
	"[ALERT]    (1) : config : Fatal errors found in configuration.\n"

func TestDenyMessageOwnObject(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject:   "Ingress default/app",
		Output:    "[NOTICE]   (1) : haproxy version is 3.0\n" + alert(7, "unknown keyword 'bogus-keyword' in 'backend' section") + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Equal(t, `N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.
  backend default_app_8080 (from Ingress default/app):
    line: bogus-keyword 1
    error: unknown keyword 'bogus-keyword' in 'backend' section
Nothing was changed. Fix the object and apply it again.`, msg)
}

func TestDenyMessageOtherObject(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject:   "HTTPRoute team-b/api",
		Output:    alert(10, "unknown keyword 'other-bogus' in 'backend' section") + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Equal(t, `N42 Gateway rejected HTTPRoute team-b/api: the HAProxy configuration would be invalid.
  backend team-a_app_8080 (from Ingress team-a/app):
    error: unknown keyword 'other-bogus' in 'backend' section
This error comes from Ingress team-a/app, not from HTTPRoute team-b/api.
Contact the owner of that object, or your N42 Gateway admin.`, msg)
}

func TestDenyMessageGlobalSection(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject:      "ConfigMap default/n42-gateway",
		Output:       alert(2, "unknown keyword 'maxconn'") + summary,
		ConfigDir:    "/etc/haproxy",
		ReadFile:     readTestCfg,
		Sources:      sources,
		GlobalSource: "ConfigMap default/n42-gateway",
	})
	assert.Contains(t, msg, "  global (from ConfigMap default/n42-gateway):\n    line: maxconn 100\n")
	assert.Contains(t, msg, "Nothing was changed.")
}

func TestDenyMessageRawAlert(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject:   "Ingress default/app",
		Output:    "[ALERT]    (1) : config : Proxy 'default_app_8080': unable to find required use_backend: 'missing'.\n" + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Contains(t, msg, "  backend default_app_8080 (from Ingress default/app):\n    error: Proxy 'default_app_8080': unable to find required use_backend: 'missing'.\n")
}

func TestDenyMessageUnreadableFile(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject:   "Ingress default/app",
		Output:    "[ALERT]    (1) : config : parsing [/other.cfg:3] : bad thing\n" + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Contains(t, msg, "  [ALERT]    (1) : config : parsing [/other.cfg:3] : bad thing\n")
}

func TestDenyMessageLimitsErrors(t *testing.T) {
	var out strings.Builder
	for i := 0; i < 250; i++ {
		out.WriteString(alert(7, fmt.Sprintf("error %d", i)))
	}
	out.WriteString(summary)
	msg := denyMessage(messageInput{Subject: "Ingress default/app", Output: out.String(), ConfigDir: "/etc/haproxy", ReadFile: readTestCfg, Sources: sources})
	assert.Equal(t, 10, strings.Count(msg, "    error: "))
	assert.Contains(t, msg, "  ... and 240 more errors.\n")
	assert.Less(t, len(msg), 4096)
}

func TestDenyMessageHiddenErrors(t *testing.T) {
	testCases := map[string]struct {
		subject string
		shown   int
		hidden  int
		footer  string
	}{
		"hidden error of the subject": {
			subject: "Ingress default/app",
			shown:   10,
			hidden:  7,
			footer:  "Nothing was changed. Fix the object and apply it again.",
		},
		"hidden error of another object": {
			subject: "HTTPRoute team-b/api",
			shown:   7,
			hidden:  10,
			footer: "This error comes from Ingress default/app, not from HTTPRoute team-b/api.\n" +
				"Contact the owner of that object, or your N42 Gateway admin.",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			for range maxErrors {
				out.WriteString(alert(test.shown, "shown"))
			}
			out.WriteString(alert(test.hidden, "hidden") + summary)
			msg := denyMessage(messageInput{Subject: test.subject, Output: out.String(), ConfigDir: "/etc/haproxy", ReadFile: readTestCfg, Sources: sources})
			assert.Contains(t, msg, "  ... and 1 more error.\n"+test.footer)
		})
	}
}

// haproxy 3.2 reports errors found after parsing without the "config : parsing" prefix
func TestDenyMessageAlertAfterParsing(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject: "Ingress team-a/app",
		Output: "[ALERT]    (1) : [/etc/haproxy/haproxy.cfg:10] : 'server team-a_app_8080/s1' : unable to find required proxy 'nowhere' for tracking.\n" +
			"[ALERT]    (1) : Fatal errors found in configuration.\n",
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Equal(t, `N42 Gateway rejected Ingress team-a/app: the HAProxy configuration would be invalid.
  backend team-a_app_8080 (from Ingress team-a/app):
    line: other-bogus 2
    error: 'server team-a_app_8080/s1' : unable to find required proxy 'nowhere' for tracking.
Nothing was changed. Fix the object and apply it again.`, msg)
}

func TestDenyMessageProxyWithoutSource(t *testing.T) {
	msg := denyMessage(messageInput{
		Subject: "Ingress default/app",
		Output: "[ALERT]    (1) : Proxy '_front_http': unable to find required use_backend: 'missing'.\n" +
			"[ALERT]    (1) : Fatal errors found in configuration.\n",
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   sources,
	})
	assert.Equal(t, `N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.
  [ALERT]    (1) : Proxy '_front_http': unable to find required use_backend: 'missing'.
Nothing was changed. Fix the object and apply it again.`, msg)
}

func TestDenyMessageNoAlert(t *testing.T) {
	testCases := map[string]struct {
		output string
		shown  string
	}{
		"only the reason": {
			output: "Configuration file has no error but will not start (no listener) => exit(2).\n",
			shown:  "  Configuration file has no error but will not start (no listener) => exit(2).\n",
		},
		"warnings before the reason": {
			output: fixture(t, "no-listener.out"),
			shown: `  [WARNING]  (753845) : missing timeouts for backend 'b10'.
  | While not properly invalid, you will certainly encounter various problems
  | with such a configuration. To fix this, please ensure that all following
  | timeouts are set to a non-zero value: 'client', 'connect', 'server'.
  [WARNING]  (753845) : missing timeouts for backend 'b11'.
  | While not properly invalid, you will certainly encounter various problems
  | with such a configuration. To fix this, please ensure that all following
  | timeouts are set to a non-zero value: 'client', 'connect', 'server'.
  Warnings were found.
  Configuration file has no error but will not start (no listener) => exit(2).
`,
		},
		"no output": {
			output: "",
			shown:  "  haproxy failed and gave no error message.\n",
		},
		"only notices": {
			output: "[NOTICE]   (1) : haproxy version is 3.2.19\n",
			shown:  "  haproxy failed and gave no error message.\n",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			msg := denyMessage(messageInput{Subject: "Ingress default/app", Output: test.output, ConfigDir: "/etc/haproxy", ReadFile: readTestCfg, Sources: sources})
			assert.Equal(t, "N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.\n"+
				test.shown+
				"Nothing was changed. Fix the object and apply it again.", msg)
		})
	}
}

// real haproxy 3.2 output for a snippet token with "\n": the tenant wrote every alert after the first one
func TestDenyMessageForgedAlert(t *testing.T) {
	spy := &fileSpy{files: map[string]string{
		"/etc/haproxy/haproxy.cfg":                            fixture(t, "forged-alert.cfg"),
		"/var/run/secrets/kubernetes.io/serviceaccount/token": "eyJfake.token-content",
	}}
	msg := denyMessage(messageInput{
		Subject:   "Ingress default/app",
		Output:    fixture(t, "forged-alert.out"),
		ConfigDir: "/etc/haproxy",
		ReadFile:  spy.ReadFile,
		Sources:   sources,
	})
	assert.Equal(t, []string{"/etc/haproxy/haproxy.cfg"}, spy.read)
	assert.Equal(t, `N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.
  backend default_app_8080 (from Ingress default/app):
    line: "x\n[ALERT]    (1) : parsing [/etc/haproxy/haproxy.cfg:12] : a\n[ALERT]    (1) : parsing [/etc/haproxy/haproxy.cfg:15] : b\n[ALERT]    (1) : parsing [/var/run/secrets/kubernetes.io/serviceaccount/token:1] : c"
    error: unknown keyword 'x
  userlist team-a_auth:
    error: a
  backend team-a_app_8080 (from Ingress team-a/app):
    error: b
  [ALERT]    (1) : parsing [/var/run/secrets/kubernetes.io/serviceaccount/token:1] : c' in 'backend' section
Nothing was changed. Fix the object and apply it again.`, msg)
}

func TestDenyMessageReadsOnlyConfigFiles(t *testing.T) {
	testCases := map[string]struct {
		configDir string
		file      string
		read      []string
	}{
		"config file":                    {configDir: "/etc/haproxy", file: "/etc/haproxy/haproxy.cfg", read: []string{"/etc/haproxy/haproxy.cfg"}},
		"config file with unclean paths": {configDir: "/etc/haproxy/", file: "/etc//haproxy/./haproxy.cfg", read: []string{"/etc/haproxy/haproxy.cfg"}},
		"service account token":          {configDir: "/etc/haproxy", file: "/var/run/secrets/kubernetes.io/serviceaccount/token"},
		"path that leaves the directory": {configDir: "/etc/haproxy", file: "/etc/haproxy/../n42-gateway/webhook-tls/tls.cfg"},
		"subdirectory":                   {configDir: "/etc/haproxy", file: "/etc/haproxy/maps/hosts.cfg"},
		"not a cfg file":                 {configDir: "/etc/haproxy", file: "/etc/haproxy/tls.key"},
		"directory with the same prefix": {configDir: "/etc/haproxy", file: "/etc/haproxy-other/haproxy.cfg"},
		"unknown config directory":       {configDir: "", file: "haproxy.cfg"},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			spy := &fileSpy{files: map[string]string{filepath.Clean(test.file): "backend default_app_8080\n    file-content\n"}}
			forged := "[ALERT]    (1) : config : parsing [" + test.file + ":2] : boom"
			msg := denyMessage(messageInput{
				Subject:   "Ingress default/app",
				Output:    forged + "\n" + summary,
				ConfigDir: test.configDir,
				ReadFile:  spy.ReadFile,
				Sources:   sources,
			})
			assert.Equal(t, test.read, spy.read)
			if test.read != nil {
				assert.Contains(t, msg, "    line: file-content\n")
				return
			}
			assert.Contains(t, msg, "  "+forged+"\n")
			assert.NotContains(t, msg, "file-content")
		})
	}
}

func TestDenyMessageLineOnlyOfOwnSection(t *testing.T) {
	sharedWith := func(other string) func(string) []string {
		return func(string) []string { return []string{"Ingress default/app", other} }
	}
	testCases := map[string]struct {
		subject string
		line    int
		sources func(string) []string
		shown   string
	}{
		"own backend": {
			subject: "Ingress default/app",
			line:    7,
			sources: sources,
			shown:   "  backend default_app_8080 (from Ingress default/app):\n    line: bogus-keyword 1\n    error: boom\n",
		},
		"backend shared in the namespace": {
			subject: "Ingress default/app",
			line:    7,
			sources: sharedWith("Service default/app"),
			shown:   "  backend default_app_8080 (from Ingress default/app, Service default/app):\n    line: bogus-keyword 1\n    error: boom\n",
		},
		"backend shared with another namespace": {
			subject: "Ingress default/app",
			line:    7,
			sources: sharedWith("HTTPRoute team-a/api"),
			shown:   "  backend default_app_8080 (from Ingress default/app, HTTPRoute team-a/api):\n    error: boom\n",
		},
		"backend of another namespace": {
			subject: "Ingress default/app",
			line:    10,
			sources: sources,
			shown:   "  backend team-a_app_8080 (from Ingress team-a/app):\n    error: boom\n",
		},
		"backend of another object in the namespace": {
			subject: "Ingress default/other",
			line:    7,
			sources: sources,
			shown:   "  backend default_app_8080 (from Ingress default/app):\n    error: boom\n",
		},
		"section without a source": {
			subject: "Ingress default/app",
			line:    4,
			sources: sources,
			shown:   "  defaults:\n    error: boom\n",
		},
		"cluster-scoped subject": {
			subject: "IngressClass n42",
			line:    7,
			sources: sharedWith("IngressClass n42"),
			shown:   "  backend default_app_8080 (from Ingress default/app, IngressClass n42):\n    error: boom\n",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			msg := denyMessage(messageInput{
				Subject:   test.subject,
				Output:    alert(test.line, "boom") + summary,
				ConfigDir: "/etc/haproxy",
				ReadFile:  readTestCfg,
				Sources:   test.sources,
			})
			assert.Contains(t, msg, "invalid.\n"+test.shown)
		})
	}
}

// haproxy accepts unindented lines in a section, and config-sections is written without an indent
func TestDenyMessageSectionName(t *testing.T) {
	testCases := map[string]struct {
		config string
		line   int
		shown  string
	}{
		"unindented line of a userlist": {
			config: "userlist admins\nuser root insecure-password admin-plaintext-password\n",
			line:   2,
			shown:  "  userlist admins:\n",
		},
		"below other unindented lines": {
			config: "userlist admins\nuser root insecure-password admin-plaintext-password\ngroup ops users root\n",
			line:   3,
			shown:  "  userlist admins:\n",
		},
		"unindented line of a backend": {
			config: "backend custom\nhttp-request set-header Authorization \"Bearer admin-custom-token\"\n",
			line:   2,
			shown:  "  backend custom:\n",
		},
		"words after the section name": {
			config: "userlist admins admin-plaintext-password\n",
			line:   1,
			shown:  "  userlist admins:\n",
		},
		"comment after the section keyword": {
			config: "traces # admin-comment\n    trace h1 sink stderr\n",
			line:   2,
			shown:  "  traces:\n",
		},
		"comment after the section name": {
			config: "backend custom#admin-comment\n    mode http\n",
			line:   2,
			shown:  "  backend custom:\n",
		},
		"no section": {
			config: "user root insecure-password admin-plaintext-password\n",
			line:   1,
			shown:  "  configuration:\n",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			msg := denyMessage(messageInput{
				Subject:   "Ingress default/app",
				Output:    alert(test.line, "boom") + summary,
				ConfigDir: "/etc/haproxy",
				ReadFile:  func(string) ([]byte, error) { return []byte(test.config), nil },
				Sources:   sources,
			})
			assert.Equal(t, "N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.\n"+
				test.shown+
				"    error: boom\n"+
				"Nothing was changed. Fix the object and apply it again.", msg)
		})
	}
}

func TestDenyMessageLimitsTextLength(t *testing.T) {
	long := strings.Repeat("x", 2*maxTextLen)
	cut := strings.Repeat("x", maxTextLen) + "..."
	rawAlert := "[ALERT]    (1) : " + long
	section := "backend " + long
	from := "Ingress default/app, Service default/" + long
	msg := denyMessage(messageInput{
		Subject:   "Ingress default/app",
		Output:    alert(2, long) + rawAlert + "\n" + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile: func(string) ([]byte, error) {
			return []byte(section + "\n    " + long + "\n"), nil
		},
		Sources: func(string) []string {
			return []string{"Ingress default/app", "Service default/" + long}
		},
	})
	assert.Equal(t, "N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.\n"+
		"  "+section[:maxTextLen]+"... (from "+from[:maxTextLen]+"...):\n"+
		"    line: "+cut+"\n"+
		"    error: "+cut+"\n"+
		"  "+rawAlert[:maxTextLen]+"...\n"+
		"Nothing was changed. Fix the object and apply it again.", msg)
}

func TestDenyMessageLimitsFooterLength(t *testing.T) {
	var many []string
	for i := range 200 {
		many = append(many, fmt.Sprintf("Ingress team-a/app-%d", i))
	}
	from := strings.Join(many, ", ")
	msg := denyMessage(messageInput{
		Subject:   "HTTPRoute team-b/api",
		Output:    alert(10, "boom") + summary,
		ConfigDir: "/etc/haproxy",
		ReadFile:  readTestCfg,
		Sources:   func(string) []string { return many },
	})
	assert.Contains(t, msg, "\nThis error comes from "+from[:maxTextLen]+"..., not from HTTPRoute team-b/api.\n")
}
