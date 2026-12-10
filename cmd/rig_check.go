package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/alexanderwanyoike/ai-mesh/provider"
	"github.com/spf13/cobra"
)

var rigCheckCmd = &cobra.Command{
	Use:   "check <model-task-id>",
	Short: "Check if Meshy can rig a model (1 credit)",
	Long:  "Check a successful Meshy model task before rigging. The check costs one Meshy credit and returns JSON with riggable, animatable, animation_type and reasons. It does not rig the model.",
	Args:  cobra.ExactArgs(1),
	RunE:  runRigCheck,
}

func init() {
	rigCheckCmd.Flags().StringVarP(&apiKey, "api-key", "k", "", "API key (overrides env var and config)")
	rigCheckCmd.Flags().IntVar(&timeoutMin, "timeout", 30, "minutes to wait for the job before giving up")
	rigCmd.AddCommand(rigCheckCmd)
}

func runRigCheck(cmd *cobra.Command, args []string) error {
	target := args[0]
	if target == "" || strings.HasSuffix(strings.ToLower(target), ".glb") {
		return fmt.Errorf("rig check needs a Meshy model task id, not a GLB file")
	}
	m := meshyHost()
	key, err := resolveKey(m)
	if err != nil {
		return err
	}
	provider.SetWaitTimeout(time.Duration(timeoutMin) * time.Minute)
	result, err := m.RigCheck(cmd.Context(), &provider.RigCheckRequest{
		APIKey: key,
		TaskID: target,
		OnSubmit: func(id string) {
			fmt.Fprintf(cmd.ErrOrStderr(), "Submitted meshy rig check job %s\n", id)
		},
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}
