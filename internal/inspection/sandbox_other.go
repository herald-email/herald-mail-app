//go:build !darwin || !cgo

package inspection

import "context"

func run(ctx context.Context, tool string, args []string, input []byte, max int) ([]byte, error) {
	return nil, errUnavailable
}
