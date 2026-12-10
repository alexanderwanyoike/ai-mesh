package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alexanderwanyoike/ai-mesh/provider"
	"github.com/spf13/cobra"
)

// Not shared with the root command's flags: cobra writes each flag's default
// into its variable at registration, so a shared -o would end up with
// whichever default registered last.
var (
	rigOutput          string
	rigHeight          float64
	rigSkeleton        string
	rigFingers         bool
	rigBasicAnimations bool
)

var rigCmd = &cobra.Command{
	Use:   "rig <model-task-id | model.glb>",
	Short: "Auto-rig a humanoid character with Meshy",
	Long: `Rig sends a humanoid character to Meshy's auto-rigger and downloads the
rigged GLB.

Pass the task id a Meshy run printed ("Submitted meshy job <id>") or a local
.glb file, which is uploaded. This command rigs textured humanoid bipeds of at most
380,000 triangles, facing +Z. The default is the Mixamo skeleton.
Use --skeleton meshyrig for the old bone names. Use --fingers for finger bones.
The rig task id is printed to stderr; hand it to 'ai-mesh animate'.`,
	Example: `  ai-mesh rig 0193a2b4-7c1e-7d2a-9f3e-5a6b7c8d9e0f --height 2.3 -o golem-rigged.glb
  ai-mesh rig golem.glb --basic-animations -o golem-rigged.glb`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runRig(cmd, args[0])
	},
}

func init() {
	rigCmd.Flags().StringVarP(&rigOutput, "output", "o", "rigged.glb", "output file path")
	rigCmd.Flags().StringVar(&rigSkeleton, "skeleton", provider.DefaultSkeletonTemplate, "skeleton template (use meshyrig for the v1 bone names)")
	rigCmd.Flags().BoolVar(&rigFingers, "fingers", false, "include finger bones")
	rigCmd.Flags().Float64Var(&rigHeight, "height", 1.7, "character height in meters; 0 keeps the model's own size")
	rigCmd.Flags().BoolVar(&rigBasicAnimations, "basic-animations", false, "also save Meshy's walking and running clips next to the output")
	rigCmd.Flags().StringVarP(&apiKey, "api-key", "k", "", "API key (overrides env var and config)")
	rigCmd.Flags().IntVar(&timeoutMin, "timeout", 30, "minutes to wait for the job before giving up")
	rootCmd.AddCommand(rigCmd)
}

// meshyHost returns the Meshy provider; only Meshy rigs and animates.
func meshyHost() *provider.Meshy {
	return provider.Get("meshy").(*provider.Meshy)
}

func runRig(cmd *cobra.Command, target string) error {
	m := meshyHost()
	key, err := resolveKey(m)
	if err != nil {
		return err
	}
	provider.SetWaitTimeout(time.Duration(timeoutMin) * time.Minute)

	req := &provider.RigRequest{
		APIKey:           key,
		SkeletonTemplate: rigSkeleton,
		IncludeFingers:   rigFingers,
		HeightMeters:     rigHeight,
		BasicAnimations:  rigBasicAnimations,
		OnSubmit: func(id string) {
			fmt.Fprintf(cmd.ErrOrStderr(), "Submitted meshy rig job %s. Animate it with:\n  ai-mesh animate %s --action <id> -o animated.glb\n", id, id)
		},
	}
	if strings.HasSuffix(strings.ToLower(target), ".glb") {
		if req.Model, err = os.ReadFile(target); err != nil {
			return fmt.Errorf("reading model: %w", err)
		}
	} else {
		req.TaskID = target
	}

	fmt.Fprintf(cmd.ErrOrStderr(), "Rigging %s (height %.2f m) ...\n", target, rigHeight)
	resp, err := m.Rig(cmd.Context(), req)
	if err != nil {
		return err
	}
	if err := writeOutput(resp.ModelData, rigOutput); err != nil {
		return err
	}
	if !rigBasicAnimations {
		return nil
	}
	if resp.Walking == nil && resp.Running == nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "Note: Meshy returned no basic walking or running clips")
		return nil
	}
	base := rigOutput
	if strings.HasSuffix(strings.ToLower(base), ".glb") {
		base = base[:len(base)-len(".glb")]
	}
	for _, clip := range []struct {
		name string
		data []byte
	}{{"walking", resp.Walking}, {"running", resp.Running}} {
		if clip.data == nil {
			continue
		}
		if err := writeOutput(clip.data, base+"-"+clip.name+".glb"); err != nil {
			return err
		}
	}
	return nil
}
