package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type modalType int

const (
	modalYN modalType = iota
	modalTextInput
	modalForm
	modalInfo
	modalPicker
)

type pickerItem struct {
	label string
	value int
}

type modalState struct {
	active    bool
	modalType modalType
	title     string
	message   string
	cmd       tea.Cmd

	input     textinput.Model
	expecting string

	formFields []formField
	formCmd    func(values map[string]string) tea.Cmd

	pickerItems  []pickerItem
	pickerCursor int
	pickerCmd    func(value int) tea.Cmd
}

type formField struct {
	label    string
	input    textinput.Model
	key      string
	isHeader bool // section title, not an editable field
}

func newModal(title, msg string, cmd tea.Cmd) modalState {
	return modalState{
		active:    true,
		modalType: modalYN,
		title:     title,
		message:   msg,
		cmd:       cmd,
	}
}

func newTextInputModal(title, msg, expecting string, cmd tea.Cmd) modalState {
	ti := textinput.New()
	ti.Placeholder = expecting
	ti.CharLimit = 64
	ti.Focus()
	return modalState{
		active:    true,
		modalType: modalTextInput,
		title:     title,
		message:   msg,
		input:     ti,
		expecting: expecting,
	}
}

func newPickerModal(title, msg string, items []pickerItem, cmd func(value int) tea.Cmd) modalState {
	return modalState{
		active:       true,
		modalType:    modalPicker,
		title:        title,
		message:      msg,
		pickerItems:  items,
		pickerCursor: 0,
		pickerCmd:    cmd,
	}
}

func newFormModal(title string, fields []formField, cmd func(values map[string]string) tea.Cmd) modalState {
	focused := false
	for i := range fields {
		if fields[i].isHeader {
			continue
		}
		fields[i].input.CharLimit = 16
		if !focused {
			fields[i].input.Focus()
			focused = true
		}
	}
	return modalState{
		active:     true,
		modalType:  modalForm,
		title:      title,
		formFields: fields,
		formCmd:    cmd,
	}
}

// formFieldIndex returns the next editable field index from `from`, wrapping.
func formFieldIndex(fields []formField, from int, dir int) int {
	n := len(fields)
	if n == 0 {
		return -1
	}
	i := from
	for step := 0; step < n; step++ {
		i = (i + dir + n) % n
		if !fields[i].isHeader {
			return i
		}
	}
	return -1
}

func (m modalState) View() string {
	if !m.active {
		return ""
	}
	body := fmt.Sprintf("%s\n", titleStyle.Render(m.title))

	if m.message != "" {
		body += fmt.Sprintf("%s\n", m.message)
	}

	switch m.modalType {
	case modalYN:
		body += fmt.Sprintf("\n%s",
			lipgloss.JoinHorizontal(lipgloss.Top,
				stateRunning.Render("[y] Yes"),
				"  ",
				statePoweroff.Render("[n] No"),
			),
		)
	case modalTextInput:
		body += fmt.Sprintf("\n%s\n\n%s",
			filterStyle.Render("Type '"+m.expecting+"' to confirm:"),
			m.input.View(),
		)
	case modalForm:
		for _, f := range m.formFields {
			if f.isHeader {
				// Header then the next field on the following line (no extra blank).
				body += fmt.Sprintf("\n%s", tableHeader.Render(f.label))
				continue
			}
			body += fmt.Sprintf("\n  %s %s", filterStyle.Render(f.label+":"), f.input.View())
		}
		body += fmt.Sprintf("\n\n%s",
			lipgloss.JoinHorizontal(lipgloss.Top,
				stateRunning.Render("[y] Apply"),
				"  ",
				statePoweroff.Render("[n] Cancel"),
			),
		)
	case modalInfo:
		body += fmt.Sprintf("\n%s",
			statusStyle.Render("press any key to close"),
		)
	case modalPicker:
		body += "\n"
		for i, it := range m.pickerItems {
			line := "  " + it.label
			if i == m.pickerCursor {
				body += cursorStyle.Render("> "+it.label) + "\n"
			} else {
				body += line + "\n"
			}
		}
		body += "\n" + statusStyle.Render("↑/↓ move • enter select • esc cancel")
	}

	return body
}
