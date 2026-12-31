package cmdutil

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/list"
	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/config"
)

const (
	CommandExifTool    string = "exiftool"
	CommandFFmpeg      string = "ffmpeg"
	CommandFFprobe     string = "ffprobe"
	CommandMKVMerge    string = "mkvmerge"
	CommandMKVPropEdit string = "mkvpropedit"
	CommandParakeet    string = "parakeet-cli"
	CommandRsync       string = "rsync"
)

// Symbols shown in front of messages and progress lines.
//
// These icons all have the same width, but are only displayed by terminals using a Nerd Font.
const (
	SymbolError   = "\uf057" // nf-fa-times_circle
	SymbolInfo    = "\uf05a" // nf-fa-info_circle
	SymbolSuccess = "\uf058" // nf-fa-check_circle
	SymbolWarning = "\uf06a" // nf-fa-exclamation_circle
)

var (
	// Whether debug mode is enabled or not.
	DebugMode bool

	// Maximum number of concurrent goroutines, or 0 to let each command use its own default.
	MaxConcurrentGoroutines int

	// All possible --output values.
	OutputFormats = []string{"json", "text", "yaml"}

	// Selected or default --output value.
	OutputFormat string
)

type Command[T ~string] interface {
	Command() *cobra.Command
	Kind() T
	Out() io.Writer
}

// Adds --output to given command.
func AddOutputFlag(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&OutputFormat, "output", "o", "text", "select output format")
	_ = cmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return OutputFormats, cobra.ShellCompDirectiveDefault
	})
}

func NewListWriter() list.Writer {
	lw := list.NewWriter()
	lw.SetStyle(list.StyleConnectedLight)
	return lw

}

func newProgressWriter(out io.Writer, expectedLength int) progress.Writer {
	pw := progress.NewWriter()
	pw.SetOutputWriter(out)
	pw.SetNumTrackersExpected(expectedLength)
	pw.SetSortBy(progress.SortByNone)
	pw.SetTrackerPosition(progress.PositionRight)
	pw.SetUpdateFrequency(RefreshInterval())
	pw.Style().Colors = progress.StyleColorsDefault
	pw.Style().Options.PercentFormat = "%3.0f%%"
	pw.Style().Options.TimeDonePrecision = time.Second
	pw.Style().Options.TimeInProgressPrecision = time.Second
	pw.Style().Options.TimeOverallPrecision = time.Second
	pw.Style().Visibility.Tracker = false
	pw.Style().Visibility.Value = false
	pw.Style().Options.DoneString = fmt.Sprintf("  %s ", pterm.Green(SymbolSuccess))
	pw.Style().Options.ErrorString = fmt.Sprintf("  %s ", pterm.Red(SymbolError))
	pw.Style().Options.PercentIndeterminate = "   "
	pw.Style().Options.Separator = ""
	pw.Style().Chars.BoxLeft = ""
	pw.Style().Chars.BoxRight = ""

	if _, _, err := pterm.GetTerminalSize(); err == nil && out == os.Stdout {
		fitProgress(pw, out, pterm.GetTerminalWidth)
	}

	return pw
}

// RefreshInterval returns the configured interval, or the progress library default if invalid.
func RefreshInterval() time.Duration {
	if refreshInterval := viper.GetDuration(config.KeyTermRefreshInterval); refreshInterval > 0 {
		return refreshInterval
	}

	return progress.DefaultUpdateFrequency
}

// StartSpinner starts a spinner using the configured terminal refresh interval.
func StartSpinner(text string) (*pterm.SpinnerPrinter, error) {
	spinner := pterm.DefaultSpinner
	spinner.Delay = RefreshInterval()

	return spinner.Start(text)
}

// Checks that value passed to --output is valid.
func OnlyValidOutputs() error {
	if !slices.Contains(OutputFormats, OutputFormat) {
		return fmt.Errorf(
			"invalid value %s for --output. Allowed values are %s",
			OutputFormat,
			strings.Join(OutputFormats, ", "),
		)
	}

	return nil
}

var mkvMergeProgressRegexp = regexp.MustCompile(`(?m)(?:progress\s+)(?P<Percentage>\d+)(?:%)`)

func GetMKVMergeProgress(str string) (percentage int, err error) {
	allProgressMatches := mkvMergeProgressRegexp.FindAllStringSubmatch(str, -1)
	if len(allProgressMatches) == 0 {
		return 0, fmt.Errorf("could not find progress percentage")
	}

	progressMatches := allProgressMatches[len(allProgressMatches)-1]

	if len(progressMatches) != 2 {
		return 0, fmt.Errorf("could not find progress percentage")
	}

	percentageIndex := mkvMergeProgressRegexp.SubexpIndex("Percentage")
	if percentageIndex == -1 {
		return 0, fmt.Errorf("could not determine progress percentage")
	}
	percentage, err = strconv.Atoi(progressMatches[percentageIndex])
	if err != nil {
		return 0, fmt.Errorf("could not parse progress percentage: %w", err)
	}

	return percentage, nil
}
