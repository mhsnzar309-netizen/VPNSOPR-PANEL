package network

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

type Runner interface {
	Run(ctx context.Context, binary string, args ...string) ([]byte, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
	if err != nil {
		// Do not pass command output back to API callers; it may include host details.
		return nil, fmt.Errorf("%s command failed", binary)
	}
	return output, nil
}
