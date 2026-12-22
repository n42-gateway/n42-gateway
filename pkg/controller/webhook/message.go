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

// Package webhook denies a change that would break the haproxy configuration, so one bad object cannot block every later update.
package webhook

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxErrors  = 10
	maxTextLen = 300
)

var (
	alertRegex = regexp.MustCompile(`^\[ALERT\]\s+\([0-9]+\)\s*:\s*(?:config\s*:\s*)?(.*)$`)
	// errors that haproxy finds after parsing have the file and line without the "parsing" word
	fileLineRegex = regexp.MustCompile(`^(?:parsing )?\[([^\]]+):([0-9]+)\]\s*:\s*(.*)$`)
	proxyRegex    = regexp.MustCompile(`(?i)\b(?:backend|proxy) '([^']+)'`)
	// haproxy 3.x starts a section only at one of these words
	sectionKeywords = []string{
		"global", "defaults", "frontend", "backend", "listen", "userlist", "peers", "resolvers", "mailers",
		"program", "http-errors", "ring", "cache", "crt-store", "traces", "log-forward", "log-profile", "fcgi-app",
		"namespace_list", "acme", "loggers", "http-hardening", "healthcheck",
	}
)

type messageInput struct {
	Subject      string // in the format of Sources, because they are compared
	Output       string
	ConfigDir    string // the rendered config dir, the only place that ReadFile is called for
	ReadFile     func(name string) ([]byte, error)
	Sources      func(backendID string) []string
	GlobalSource string // empty if the global ConfigMap is unknown
}

type configError struct {
	section string
	sources []string
	line    string
	message string
	raw     string
}

func denyMessage(in messageInput) string {
	errs := parseErrors(in)
	var b strings.Builder
	fmt.Fprintf(&b, "N42 Gateway rejected %s: the HAProxy configuration would be invalid.\n", in.Subject)
	var others []string
	own := false
	for i, e := range errs {
		if slices.Contains(e.sources, in.Subject) {
			own = true
		}
		// the footer names only objects that the message shows, so it stays short
		if i >= maxErrors {
			continue
		}
		for _, s := range e.sources {
			if !slices.Contains(others, s) {
				others = append(others, s)
			}
		}
		if e.raw != "" {
			fmt.Fprintf(&b, "  %s\n", truncate(e.raw))
			continue
		}
		if len(e.sources) > 0 {
			fmt.Fprintf(&b, "  %s (from %s):\n", truncate(e.section), truncate(strings.Join(e.sources, ", ")))
		} else {
			fmt.Fprintf(&b, "  %s:\n", truncate(e.section))
		}
		if e.line != "" {
			fmt.Fprintf(&b, "    line: %s\n", truncate(e.line))
		}
		fmt.Fprintf(&b, "    error: %s\n", truncate(e.message))
	}
	if more := len(errs) - maxErrors; more == 1 {
		b.WriteString("  ... and 1 more error.\n")
	} else if more > 1 {
		fmt.Fprintf(&b, "  ... and %d more errors.\n", more)
	}
	if len(others) > 0 && !own {
		fmt.Fprintf(&b, "This error comes from %s, not from %s.\n", truncate(strings.Join(others, ", ")), in.Subject)
		b.WriteString("Contact the owner of that object, or your N42 Gateway admin.")
	} else {
		b.WriteString("Nothing was changed. Fix the object and apply it again.")
	}
	return b.String()
}

func parseErrors(in messageInput) []configError {
	files := map[string][]string{}
	var errs []configError
	for _, out := range strings.Split(in.Output, "\n") {
		out = strings.TrimSpace(out)
		match := alertRegex.FindStringSubmatch(out)
		if match == nil {
			continue
		}
		text := match[1]
		if strings.HasPrefix(text, "Error(s) found in configuration file") || strings.HasPrefix(text, "Fatal errors found in configuration") {
			continue
		}
		if p := fileLineRegex.FindStringSubmatch(text); p != nil {
			name := filepath.Clean(p[1])
			lines, found := files[name]
			if !found {
				lines = in.readConfig(name)
				files[name] = lines
			}
			n, err := strconv.Atoi(p[2])
			if err != nil || n < 1 || n > len(lines) {
				errs = append(errs, configError{raw: out})
				continue
			}
			section := sectionAt(lines, n)
			e := configError{section: section, sources: in.sourcesOf(section), message: p[3]}
			// security: a section of another namespace can hold its secrets, e.g. userlist passwords or header tokens
			if in.ownsAll(e.sources) {
				e.line = strings.TrimSpace(lines[n-1])
			}
			errs = append(errs, e)
			continue
		}
		if p := proxyRegex.FindStringSubmatch(text); p != nil {
			section := "backend " + p[1]
			// haproxy also says "Proxy" for a frontend, so only a name with sources is a backend
			if from := in.sourcesOf(section); len(from) > 0 {
				errs = append(errs, configError{section: section, sources: from, message: text})
				continue
			}
		}
		errs = append(errs, configError{raw: out})
	}
	if len(errs) > 0 {
		return errs
	}
	// haproxy can fail without an alert, e.g. "will not start (no listener)", and the user still needs the reason
	for _, out := range strings.Split(in.Output, "\n") {
		out = strings.TrimSpace(out)
		if out != "" && !strings.HasPrefix(out, "[NOTICE]") {
			errs = append(errs, configError{raw: out})
		}
	}
	if len(errs) == 0 {
		return []configError{{raw: "haproxy failed and gave no error message."}}
	}
	// haproxy prints the reason last, after any number of warnings
	return errs[max(0, len(errs)-maxErrors):]
}

func (in messageInput) readConfig(name string) []string {
	// security: a tenant can forge alerts, and the webhook is able to read its own token and TLS key
	if in.ConfigDir == "" || filepath.Ext(name) != ".cfg" || filepath.Dir(name) != filepath.Clean(in.ConfigDir) {
		return nil
	}
	content, err := in.ReadFile(name)
	if err != nil {
		return nil
	}
	return strings.Split(string(content), "\n")
}

func (in messageInput) ownsAll(sources []string) bool {
	namespace, namespaced := namespaceOf(in.Subject)
	if !namespaced || !slices.Contains(sources, in.Subject) {
		return false
	}
	for _, source := range sources {
		if ns, found := namespaceOf(source); !found || ns != namespace {
			return false
		}
	}
	return true
}

func namespaceOf(source string) (string, bool) {
	_, name, _ := strings.Cut(source, " ")
	namespace, _, found := strings.Cut(name, "/")
	return namespace, found
}

func truncate(text string) string {
	if runes := []rune(text); len(runes) > maxTextLen {
		return string(runes[:maxTextLen]) + "..."
	}
	return text
}

func (in messageInput) sourcesOf(section string) []string {
	if id, found := strings.CutPrefix(section, "backend "); found && in.Sources != nil {
		return in.Sources(id)
	}
	if (section == "global" || section == "defaults") && in.GlobalSource != "" {
		return []string{in.GlobalSource}
	}
	return nil
}

func sectionAt(lines []string, n int) string {
	for i := n - 1; i >= 0; i-- {
		line := lines[i]
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		// haproxy ends a line at "#", so a comment is not a part of the name
		header, _, _ := strings.Cut(line, "#")
		fields := strings.Fields(header)
		// security: haproxy accepts unindented lines in a section, and the section name is always shown
		if len(fields) == 0 || !slices.Contains(sectionKeywords, fields[0]) {
			continue
		}
		return strings.Join(fields[:min(len(fields), 2)], " ")
	}
	return "configuration"
}
