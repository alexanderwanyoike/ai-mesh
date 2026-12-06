package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/alexanderwanyoike/ai-mesh/provider"
	"github.com/spf13/cobra"
)

var (
	animateOutput  string
	animateActions []int
)

var animateCmd = &cobra.Command{
	Use:   "animate <rig-task-id>",
	Short: "Animate a Meshy-rigged character with library actions",
	Long: `Animate applies actions from Meshy's animation library to a character
rigged with 'ai-mesh rig' and downloads the animated GLB.

Pass the rig task id 'ai-mesh rig' printed and one --action per clip (1 to 10).
Several actions come back as one GLB holding one clip per action. Find action
ids with 'ai-mesh actions'.`,
	Example: `  ai-mesh animate 0193a2b4-7c1e-7d2a-9f3e-5a6b7c8d9e0f --action 14 -o golem-idle.glb
  ai-mesh animate 0193a2b4-7c1e-7d2a-9f3e-5a6b7c8d9e0f --action 14 --action 0 --action 4 -o golem-anims.glb`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAnimate(args[0])
	},
}

func init() {
	animateCmd.Flags().IntSliceVar(&animateActions, "action", nil, "library action id; repeat for several clips in one GLB")
	animateCmd.Flags().StringVarP(&animateOutput, "output", "o", "animated.glb", "output file path")
	animateCmd.Flags().StringVarP(&apiKey, "api-key", "k", "", "API key (overrides env var and config)")
	animateCmd.Flags().IntVar(&timeoutMin, "timeout", 30, "minutes to wait for the job before giving up")
	_ = animateCmd.MarkFlagRequired("action")
	rootCmd.AddCommand(animateCmd)
}

func runAnimate(rigTaskID string) error {
	m := meshyHost()
	key, err := resolveKey(m)
	if err != nil {
		return err
	}
	provider.SetWaitTimeout(time.Duration(timeoutMin) * time.Minute)

	fmt.Fprintf(os.Stderr, "Animating rig %s with actions %v ...\n", rigTaskID, animateActions)
	resp, err := m.Animate(context.Background(), &provider.AnimateRequest{
		APIKey:    key,
		RigTaskID: rigTaskID,
		ActionIDs: animateActions,
		OnSubmit: func(id string) {
			fmt.Fprintf(os.Stderr, "Submitted meshy animation job %s\n", id)
		},
	})
	if err != nil {
		return err
	}
	return writeOutput(resp.ModelData, animateOutput)
}
