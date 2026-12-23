package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// Watch stages once and then stages again whenever a source file changes. It
// polls (the standard library has no file notifications), like the file
// watcher of cmd/fastapi-go. A failed staging is reported and the next change
// tries again. It returns nil when ctx is cancelled, which is the only way out:
// the ticker is stopped on return.
func Watch(ctx context.Context, opts StageOptions, interval time.Duration, stdout, stderr io.Writer) error {
	if interval <= 0 {
		return usageErr("-interval must be positive")
	}
	stage := func() {
		if err := Stage(opts, stdout); err != nil {
			fmt.Fprintf(stderr, "docsmacro stage: %v\n", err)
		}
	}
	last := fingerprint(opts.Root)
	stage()
	fmt.Fprintf(stdout, "watching for changes (every %s); stop with Ctrl-C\n", interval)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			fp := fingerprint(opts.Root)
			if fp == last {
				continue
			}
			last = fp
			stage()
		}
	}
}
