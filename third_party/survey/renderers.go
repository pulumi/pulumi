package survey

// PULUMI FORK: Go renderers that replace upstream's text/template prompt templates (see core/template.go). Each one
// produces exactly what the template next to it in the prompt's file produced. The editor and multiline prompts are
// not used by Pulumi and have no renderer, so they fail with an error if used.

import (
	"strings"

	"github.com/AlecAivazis/survey/v2/core"
)

// optionRenderers render a single option of a select or multi-select (the template's "option" block), which
// computeCursorOffset uses to measure how many lines each option takes.
var optionRenderers = map[string]core.Renderer{}

func init() {
	core.RegisterRenderer(ErrorTemplate, renderError)
	core.RegisterRenderer(SelectQuestionTemplate, renderSelect)
	core.RegisterRenderer(MultiSelectQuestionTemplate, renderMultiSelect)
	core.RegisterRenderer(InputQuestionTemplate, renderInput)
	core.RegisterRenderer(ConfirmQuestionTemplate, renderConfirm)
	core.RegisterRenderer(PasswordQuestionTemplate, renderPassword)
	optionRenderers[SelectQuestionTemplate] = renderSelectOption
	optionRenderers[MultiSelectQuestionTemplate] = renderMultiSelectOption
}

func renderError(data interface{}, color core.ColorFunc) string {
	d := data.(*ErrorTemplateData)
	return color(d.Icon.Format) + d.Icon.Text + " Sorry, your reply was invalid: " + d.Error.Error() +
		color("reset") + "\n"
}

// writeHelpAndQuestion writes the help line (when shown) and the question icon that start every prompt.
func writeHelpAndQuestion(b *strings.Builder, color core.ColorFunc, config *PromptConfig, showHelp bool, help string) {
	if showHelp {
		b.WriteString(color(config.Icons.Help.Format) + config.Icons.Help.Text + " " + help + color("reset") + "\n")
	}
	b.WriteString(color(config.Icons.Question.Format) + config.Icons.Question.Text + " " + color("reset"))
}

func renderSelectOption(data interface{}, color core.ColorFunc) string {
	d := data.(SelectTemplateData)
	var b strings.Builder
	if d.SelectedIndex == d.CurrentIndex {
		b.WriteString(color(d.Config.Icons.SelectFocus.Format) + d.Config.Icons.SelectFocus.Text + " ")
	} else {
		b.WriteString(color("default") + "  ")
	}
	b.WriteString(d.CurrentOpt.Value)
	if desc := d.GetDescription(d.CurrentOpt); desc != "" {
		b.WriteString(" - " + color("cyan") + desc)
	}
	b.WriteString(color("reset") + "\n")
	return b.String()
}

func renderSelect(data interface{}, color core.ColorFunc) string {
	d := data.(SelectTemplateData)
	var b strings.Builder
	writeHelpAndQuestion(&b, color, d.Config, d.ShowHelp, d.Help)
	b.WriteString(color("default+hb") + d.Message + d.FilterMessage + color("reset"))
	if d.ShowAnswer {
		b.WriteString(color("cyan") + " " + d.Answer + color("reset") + "\n")
		return b.String()
	}
	b.WriteString("  " + color("cyan") + "[Use arrows to move, type to filter")
	if d.Help != "" && !d.ShowHelp {
		b.WriteString(", " + d.Config.HelpInput + " for more help")
	}
	b.WriteString("]" + color("reset") + "\n")
	for ix, opt := range d.PageEntries {
		b.WriteString(renderSelectOption(d.IterateOption(ix, opt), color))
	}
	return b.String()
}

func renderMultiSelectOption(data interface{}, color core.ColorFunc) string {
	// RenderWithCursorOffset measures every prompt's options with the multi-select template, even a select's. Upstream,
	// executing that template on select data fails and the measurement is ignored; this does the same.
	d, ok := data.(MultiSelectTemplateData)
	if !ok {
		return ""
	}
	icons := d.Config.Icons
	var b strings.Builder
	if d.SelectedIndex == d.CurrentIndex {
		b.WriteString(color(icons.SelectFocus.Format) + icons.SelectFocus.Text + color("reset"))
	} else {
		b.WriteString(" ")
	}
	if d.Checked[d.CurrentOpt.Index] {
		b.WriteString(color(icons.MarkedOption.Format) + " " + icons.MarkedOption.Text + " ")
	} else {
		b.WriteString(color(icons.UnmarkedOption.Format) + " " + icons.UnmarkedOption.Text + " ")
	}
	b.WriteString(color("reset") + " " + d.CurrentOpt.Value)
	if desc := d.GetDescription(d.CurrentOpt); desc != "" {
		b.WriteString(" - " + color("cyan") + desc + color("reset"))
	}
	b.WriteString("\n")
	return b.String()
}

func renderMultiSelect(data interface{}, color core.ColorFunc) string {
	d := data.(MultiSelectTemplateData)
	var b strings.Builder
	writeHelpAndQuestion(&b, color, d.Config, d.ShowHelp, d.Help)
	b.WriteString(color("default+hb") + d.Message + d.FilterMessage + color("reset"))
	if d.ShowAnswer {
		b.WriteString(color("cyan") + " " + d.Answer + color("reset") + "\n")
		return b.String()
	}
	b.WriteString("  " + color("cyan") + "[Use arrows to move, space to select,")
	if !d.Config.RemoveSelectAll {
		b.WriteString(" <right> to all,")
	}
	if !d.Config.RemoveSelectNone {
		b.WriteString(" <left> to none,")
	}
	b.WriteString(" type to filter")
	if d.Help != "" && !d.ShowHelp {
		b.WriteString(", " + d.Config.HelpInput + " for more help")
	}
	b.WriteString("]" + color("reset") + "\n")
	for ix, opt := range d.PageEntries {
		b.WriteString(renderMultiSelectOption(d.IterateOption(ix, opt), color))
	}
	return b.String()
}

func renderInput(data interface{}, color core.ColorFunc) string {
	d := data.(InputTemplateData)
	var b strings.Builder
	writeHelpAndQuestion(&b, color, d.Config, d.ShowHelp, d.Help)
	b.WriteString(color("default+hb") + d.Message + " " + color("reset"))
	switch {
	case d.ShowAnswer:
		b.WriteString(color("cyan") + d.Answer + color("reset") + "\n")
	case len(d.PageEntries) > 0:
		b.WriteString(d.Answer + " [Use arrows to move, enter to select, type to continue]\n")
		for ix, choice := range d.PageEntries {
			if ix == d.SelectedIndex {
				b.WriteString(color(d.Config.Icons.SelectFocus.Format) + d.Config.Icons.SelectFocus.Text + " ")
			} else {
				b.WriteString(color("default") + "  ")
			}
			b.WriteString(choice.Value + color("reset") + "\n")
		}
	default:
		showHelpHint := d.Help != "" && !d.ShowHelp
		if showHelpHint || d.Suggest != nil {
			b.WriteString(color("cyan") + "[")
			if showHelpHint {
				b.WriteString(d.Config.HelpInput + " for help")
				if d.Suggest != nil {
					b.WriteString(", ")
				}
			}
			if d.Suggest != nil {
				b.WriteString(color("cyan") + d.Config.SuggestInput + " for suggestions")
			}
			b.WriteString("]" + color("reset") + " ")
		}
		if d.Default != "" {
			b.WriteString(color("white") + "(" + d.Default + ") " + color("reset"))
		}
	}
	return b.String()
}

func renderConfirm(data interface{}, color core.ColorFunc) string {
	d := data.(ConfirmTemplateData)
	var b strings.Builder
	writeHelpAndQuestion(&b, color, d.Config, d.ShowHelp, d.Help)
	b.WriteString(color("default+hb") + d.Message + " " + color("reset"))
	if d.Answer != "" {
		b.WriteString(color("cyan") + d.Answer + color("reset") + "\n")
		return b.String()
	}
	if d.Help != "" && !d.ShowHelp {
		b.WriteString(color("cyan") + "[" + d.Config.HelpInput + " for help]" + color("reset") + " ")
	}
	if d.Default {
		b.WriteString(color("white") + "(Y/n) " + color("reset"))
	} else {
		b.WriteString(color("white") + "(y/N) " + color("reset"))
	}
	return b.String()
}

func renderPassword(data interface{}, color core.ColorFunc) string {
	d := data.(PasswordTemplateData)
	var b strings.Builder
	writeHelpAndQuestion(&b, color, d.Config, d.ShowHelp, d.Help)
	b.WriteString(color("default+hb") + d.Message + " " + color("reset"))
	if d.Help != "" && !d.ShowHelp {
		b.WriteString(color("cyan") + "[" + d.Config.HelpInput + " for help]" + color("reset") + " ")
	}
	return b.String()
}
