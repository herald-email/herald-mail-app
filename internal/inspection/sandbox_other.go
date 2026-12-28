//go:build !darwin || !arm64 || !cgo

package inspection

import "context"

func run(ctx context.Context, tool string, args []string, input []byte, max int) ([]byte, error) {
	return nil, errUnavailable
}

func parsedPages([]byte) int { return 0 }

const supportedWorker = false
