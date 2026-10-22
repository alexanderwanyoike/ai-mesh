package cmd

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/alexanderwanyoike/ai-mesh/provider"
	"github.com/spf13/cobra"
)

var (
	actionsCategory    string
	actionsSubCategory string
)

var actionsCmd = &cobra.Command{
	Use:   "actions [search]",
	Short: "List Meshy's animation library for 'ai-mesh animate'",
	Long: `Actions lists the clips in Meshy's animation library: the id to pass to
'ai-mesh animate --action', then the name, category and sub-category. A search
term, --category and --sub-category narrow the list. Listing costs no credits.

Categories: WalkAndRun, BodyMovements, DailyActions, Fighting, Dancing.`,
	Example: `  ai-mesh actions
  ai-mesh actions walk
  ai-mesh actions --category Fighting`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		search := ""
		if len(args) == 1 {
			search = args[0]
		}
		return runActions(search)
	},
}

func init() {
	actionsCmd.Flags().StringVar(&actionsCategory, "category", "", "only this category, e.g. WalkAndRun or Fighting")
	actionsCmd.Flags().StringVar(&actionsSubCategory, "sub-category", "", "only this sub-category")
	actionsCmd.Flags().StringVarP(&apiKey, "api-key", "k", "", "API key (overrides env var and config)")
	rootCmd.AddCommand(actionsCmd)
}

func runActions(search string) error {
	m := meshyHost()
	key, err := resolveKey(m)
	if err != nil {
		return err
	}
	actions, err := m.Actions(context.Background(), key, provider.ActionFilter{
		Search:      search,
		Category:    actionsCategory,
		SubCategory: actionsSubCategory,
	})
	if err != nil {
		return err
	}
	if len(actions) == 0 {
		fmt.Fprintln(os.Stderr, "No actions match")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tCATEGORY\tSUB-CATEGORY")
	for _, a := range actions {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", a.ID, a.Name, a.Category, a.SubCategory)
	}
	return w.Flush()
}
