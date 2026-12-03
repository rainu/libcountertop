package pcm

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"sync"
)

// nativePCM runs the installed, network-disabled decoder in audio-only mode.
// It only receives bytes, never the URL, headers or credentials. Its output is
// bounded, interleaved 48 kHz stereo s16le, matching the device media lane.
type nativePCM struct {
	cmd    *exec.Cmd
	output io.ReadCloser
	source io.Closer
	cancel context.CancelFunc
	once   sync.Once
	err    error
}

func openNativePCM(ctx context.Context, helper string, source io.ReadCloser) (*nativePCM, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, helper, "--audio")
	cmd.Stdin = source
	output, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, &Failure{Code: "decoder_unavailable", Message: "Audio decoder is unavailable."}
	}
	if err = cmd.Start(); err != nil {
		cancel()
		output.Close()
		return nil, &Failure{Code: "decoder_unavailable", Message: "Audio decoder is unavailable."}
	}
	return &nativePCM{cmd: cmd, output: output, source: source, cancel: cancel}, nil
}

func (d *nativePCM) reap() error {
	d.once.Do(func() {
		// A decoder may reject its input before the HTTP source ends.
		_ = d.source.Close()
		d.err = d.cmd.Wait()
	})
	return d.err
}
func (d *nativePCM) Read(p []byte) (int, error) {
	n, err := d.output.Read(p)
	if errors.Is(err, io.EOF) {
		if d.reap() != nil {
			return n, &Failure{
				Code:    "decode_error",
				Message: "Unsupported or damaged media, or audio decoder failure.",
			}
		}
	}
	return n, err
}
func (d *nativePCM) Close() error {
	d.cancel()
	_ = d.source.Close()
	_ = d.output.Close()
	return d.reap()
}

type readCloser struct {
	io.Reader
	io.Closer
}
