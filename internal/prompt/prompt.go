package prompt

import (
	"errors"
	"fmt"

	"github.com/pterm/pterm"
)

// ErrInterrupted is returned when the user leaves a prompt with ^C.
var ErrInterrupted = errors.New("interrupted")

// Abstracts interactive prompting so that process functions can be tested without a TTY.
type Prompter interface {
	// Asks the user a yes/no question.
	//   - Returns true if confirmed, false if declined.
	//   - Returns an error only on interrupt (^C).
	Confirm(label string, defaultValue bool) (bool, error)

	// Asks the user for a text value with a default.
	//   - Returns the entered string (or defaultValue if accepted as-is).
	//   - Returns an error only on interrupt (^C).
	Input(label, defaultValue string) (string, error)

	// Asks the user to pick one of the given options.
	//   - Returns the selected option (or defaultOption if accepted as-is).
	//   - Returns an error only on interrupt (^C).
	Select(label string, options []string, defaultOption string) (string, error)
}

// SelectMediaType asks the user to pick one of the given media types.
// It returns [ErrInterrupted] on ^C so that callers can clean up, unlike pterm which exits the process.
func SelectMediaType(options ...string) (string, error) {
	isInterrupted := false
	selected, err := pterm.DefaultInteractiveSelect.
		WithDefaultText("Select media type").
		WithOptions(options).
		WithOnInterruptFunc(func() {
			isInterrupted = true
		}).
		Show()
	if isInterrupted {
		return "", ErrInterrupted
	}
	if err != nil {
		return "", fmt.Errorf("failed to select media type: %w", err)
	}
	return selected, nil
}

// Uses pterm for real terminal interaction.
type InteractivePrompter struct{}

// Returns a Prompter that interacts with the user via the terminal.
func NewInteractive() Prompter {
	return &InteractivePrompter{}
}

func (p *InteractivePrompter) Confirm(label string, defaultValue bool) (bool, error) {
	isInterrupted := false
	result, err := pterm.DefaultInteractiveConfirm.
		WithConfirmText("y").
		WithDefaultText(label).
		WithDefaultValue(defaultValue).
		WithOnInterruptFunc(func() {
			isInterrupted = true
		}).
		Show()
	if isInterrupted {
		pterm.Println()
		return false, ErrInterrupted
	}
	if err != nil {
		return false, fmt.Errorf("failed to handle confirm: %w", err)
	}
	if !result {
		return false, nil
	}
	return true, nil
}

func (p *InteractivePrompter) Input(label, defaultValue string) (string, error) {
	isInterrupted := false
	result, err := pterm.DefaultInteractiveTextInput.
		WithDefaultText(label).
		WithDefaultValue(defaultValue).
		WithOnInterruptFunc(func() {
			isInterrupted = true
		}).
		Show()
	if isInterrupted {
		return "", ErrInterrupted
	}
	if err != nil {
		return "", fmt.Errorf("failed to handle input: %w", err)
	}
	return result, nil
}

func (p *InteractivePrompter) Select(label string, options []string, defaultOption string) (string, error) {
	isInterrupted := false
	selected, err := pterm.DefaultInteractiveSelect.
		WithDefaultText(label).
		WithOptions(options).
		WithDefaultOption(defaultOption).
		WithMaxHeight(10).
		WithOnInterruptFunc(func() {
			isInterrupted = true
		}).
		Show()
	if isInterrupted {
		return "", ErrInterrupted
	}
	if err != nil {
		return "", fmt.Errorf("failed to handle selection: %w", err)
	}
	return selected, nil
}

// Automatically confirms everything and accepts defaults.
type AutoPrompter struct{}

// Returns a Prompter that auto-confirms and accepts all defaults.
func NewAuto() Prompter {
	return &AutoPrompter{}
}

func (p *AutoPrompter) Confirm(_ string, _ bool) (bool, error) {
	return true, nil
}

func (p *AutoPrompter) Input(_, defaultValue string) (string, error) {
	return defaultValue, nil
}

func (p *AutoPrompter) Select(_ string, _ []string, defaultOption string) (string, error) {
	return defaultOption, nil
}
