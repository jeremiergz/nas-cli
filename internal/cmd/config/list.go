package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v4"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	listDesc = "List configuration entries"
)

func newListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: listDesc,
		Long:  listDesc + ".",
		PreRunE: func(cmd *cobra.Command, args []string) error {
			err := cmdutil.OnlyValidOutputs()
			if err != nil {
				return err
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			var toPrint string
			switch cmdutil.OutputFormat {
			case "json":
				out, _ := json.MarshalIndent(viper.AllSettings(), "", "  ")
				toPrint = strings.TrimSpace(string(out))

			case "text":
				values := []string{}
				isTerminal := ui.IsTerminal(out)
				width := ui.MaxWidth(config.OrderedKeys)
				for _, key := range config.OrderedKeys {
					if isTerminal {
						values = append(values, fmt.Sprintf("%s  %v", ui.Details(ui.Pad(key, width)), viper.Get(key)))
					} else {
						values = append(values, fmt.Sprintf("%s=%v", key, viper.Get(key)))
					}
				}
				toPrint = strings.Join(values, "\n")

			case "yaml":
				var buf bytes.Buffer
				encoder := yaml.NewEncoder(&buf)
				encoder.SetIndent(2)
				if err := encoder.Encode(viper.AllSettings()); err != nil {
					return fmt.Errorf("failed to encode output: %w", err)
				}
				toPrint = strings.TrimSpace(buf.String())
			}

			fmt.Fprintln(out, toPrint)

			return nil
		},
	}

	cmdutil.AddOutputFlag(cmd)

	return cmd
}
