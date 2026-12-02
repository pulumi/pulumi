package core

// PULUMI FORK: upstream renders prompts with text/template. Executing any template stops the Go linker from removing
// unused methods across the whole binary, so this fork replaces the templates with hand-written Go renderers that
// produce the same output. Each prompt registers a renderer for its template string with RegisterRenderer.

import (
	"fmt"
	"os"
	"sync"

	"github.com/mgutz/ansi"
)

// DisableColor can be used to make testing reliable
var DisableColor = false

// ColorFunc turns an ansi style (see https://github.com/mgutz/ansi#style-format) into an escape sequence.
type ColorFunc func(style string) string

// Renderer renders a prompt's template data. It is called with a no-op ColorFunc for the layout output.
type Renderer func(data interface{}, color ColorFunc) string

var (
	renderers     = map[string]Renderer{}
	renderersLock sync.RWMutex
)

// RegisterRenderer registers the Go renderer to use in place of the given template.
func RegisterRenderer(tmpl string, r Renderer) {
	renderersLock.Lock()
	defer renderersLock.Unlock()
	renderers[tmpl] = r
}

// LookupRenderer returns the renderer registered for the given template.
func LookupRenderer(tmpl string) (Renderer, bool) {
	renderersLock.RLock()
	defer renderersLock.RUnlock()
	r, ok := renderers[tmpl]
	return r, ok
}

// NoColor is the ColorFunc used for layout output and when color is disabled.
func NoColor(string) string { return "" }

func envColorDisabled() bool {
	return os.Getenv("NO_COLOR") != "" || os.Getenv("CLICOLOR") == "0"
}

func envColorForced() bool {
	val, ok := os.LookupEnv("CLICOLOR_FORCE")
	return ok && val != "0"
}

// UserColor returns the ColorFunc to use for output shown to the user.
func UserColor() ColorFunc {
	if DisableColor || (envColorDisabled() && !envColorForced()) {
		return NoColor
	}
	return ansi.ColorCode
}

// RunTemplate returns two formatted strings given a template and
// the data it requires. The first string returned is generated for
// user-facing output and may or may not contain ANSI escape codes
// for colored output. The second string does not contain escape codes
// and can be used by the renderer for layout purposes.
func RunTemplate(tmpl string, data interface{}) (string, string, error) {
	r, ok := LookupRenderer(tmpl)
	if !ok {
		return "", "", fmt.Errorf("survey: no renderer registered for this template")
	}
	return r(data, UserColor()), r(data, NoColor), nil
}
