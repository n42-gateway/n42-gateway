/*
Copyright 2019 The HAProxy Ingress Controller Authors.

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

package template

import (
	"fmt"
	"reflect"
	"strings"
	gotemplate "text/template"

	"dario.cat/mergo"
	"github.com/Masterminds/sprig/v3"
	"k8s.io/klog/v2"

	"github.com/n42-gateway/n42-gateway/pkg/utils"
)

func createFuncMap() gotemplate.FuncMap {
	fnc := gotemplate.FuncMap{
		"map": func(v ...interface{}) map[string]interface{} {
			d := make(map[string]interface{}, len(v))
			for i := range v {
				d[fmt.Sprintf("p%d", i+1)] = v[i]
			}
			return d
		},
		"iif": func(iif bool, t, f interface{}) interface{} {
			if iif {
				return t
			}
			return f
		},
		"short": func(size int, ilist interface{}) []interface{} {
			list := reflect.ValueOf(ilist)
			listlen := list.Len()
			if size < 1 {
				return []interface{}{list.Interface()}
			}
			out := make([]interface{}, (listlen+size-1)/size)
			for i := range out {
				last := size*i + size
				if last >= listlen {
					last = listlen
				}
				out[i] = list.Slice(size*i, last).Interface()
			}
			return out
		},
		"haquote": func(s string) string {
			// put in single quotes
			// escape single quotes inside as ' "'" ' (without the spaces)
			return "'" + strings.ReplaceAll(s, `'`, `'"'"'`) + "'"
		},
		"sanitize": func(s string) string {
			return utils.ReplaceControlBytes(s)
		},
		"ha_lfquote": haLogFormatQuote,
	}
	if err := mergo.Merge(&fnc, sprig.TxtFuncMap()); err != nil {
		klog.Exitf("Cannot merge funcMap and sprig.FuncMap(): %v", err)
	}
	return fnc
}

var funcMap = createFuncMap()

// logFormatEscaper escapes the characters that HAProxy reads as syntax
// inside a double-quoted log-format argument. The replacer does a single
// pass over the input, so a backslash it adds is never escaped again.
var logFormatEscaper = strings.NewReplacer(
	`\`, `\\`, // escape character inside double quotes
	`"`, `\"`, // ends the double-quoted argument
	`$`, `\$`, // starts an environment variable inside double quotes
	`%`, `%%`, // starts a log-format expression
)

// haLogFormatQuote puts s in double quotes, as a literal string for an
// argument that HAProxy parses as log-format, like a set-header value.
//
// Control bytes are replaced first, so that a line break cannot end the
// configuration line. The escaper must run after this replacement: it
// changes the `\n` that ReplaceControlBytes writes into `\\n`, which
// HAProxy reads as the literal text `\n` and not as a line break.
//
// A tab is kept: it is valid in a header value, and HAProxy keeps a tab
// that is inside double quotes.
func haLogFormatQuote(s string) string {
	parts := strings.Split(s, "\t")
	for i := range parts {
		parts[i] = utils.ReplaceControlBytes(parts[i])
	}
	return `"` + logFormatEscaper.Replace(strings.Join(parts, "\t")) + `"`
}
