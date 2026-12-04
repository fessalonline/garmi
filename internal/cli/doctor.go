package cli

import (
	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/doctor"
)

func newDoctorCommand() *command.Command {
	return &command.Command{
		Use:   "doctor",
		Short: "Check Go, TinyGo, gqlgen, Air, TypeScript 7.1, codegen and AI tool installations",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			if !doctor.Print(out(cmd), doctor.Run(cmd.Context(), doctor.ExecProber{})) {
				return failf("required tools are missing")
			}
			return nil
		},
	}
}
