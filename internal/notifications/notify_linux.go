//go:build linux

package notifications

import (
	"context"
)

type platformNotifier struct {
	opts Options
}

func newPlatformNotifier(opts Options) Notifier {
	return platformNotifier{opts: opts}
}

func (n platformNotifier) Notify(ctx context.Context, req Request) error {
	return SendCommand(ctx, req)
}

func (n platformNotifier) Responses() <-chan string { return nil }
func (n platformNotifier) Capabilities() Capabilities {
	return Capabilities{Delivery: true, Activation: false, Platform: "linux"}
}
func (n platformNotifier) Close() error { return nil }
