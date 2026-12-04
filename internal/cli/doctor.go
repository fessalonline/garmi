package cli

import (
	"github.com/spf13/cobra"

	"github.com/fessalonline/garmi/internal/doctor"
)

func newDoctorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check Go, TinyGo, gqlgen, Air, TypeScript 7.1, codegen and AI tool installations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !doctor.Print(out(cmd), doctor.Run(cmd.Context(), doctor.ExecProber{})) {
				return failf("required tools are missing")
			}
			return nil
		},
	}
}
