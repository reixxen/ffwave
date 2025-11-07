package transcoder

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/reixxen/ffwave/pkg/exec"
)

const (
	ffmpegPath  = "ffmpeg"
	ffprobePath = "ffprobe"
)

type FFmpegClient struct {
	exec.Interface
}

func NewFFmpegClient(exec exec.Interface) (*FFmpegClient, error) {
	if _, err := exec.LookPath(ffmpegPath); err != nil {
		return nil, fmt.Errorf("ffmpeg not found: %w", err)
	}
	if _, err := exec.LookPath(ffprobePath); err != nil {
		return nil, fmt.Errorf("ffprobe not found: %w", err)
	}
	return &FFmpegClient{exec}, nil
}

func (c *FFmpegClient) Run(ctx context.Context, args []string) error {
	cmd := c.CommandContext(ctx, ffmpegPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		var exitErr exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("ffmpeg failed (exit code %d): %w\nstderr:\n%s", exitErr.ExitStatus(), err, stderr.String())
		}
		return fmt.Errorf("ffmpeg failed: %v\nstderr:\n%s", err, stderr.String())
	}
	return nil
}

func (c *FFmpegClient) RunProbe(ctx context.Context, fileName string) ([]byte, error) {
	args := []string{
		"-v", "error",
		"-show_format",
		"-show_streams",
		"-of", "json",
		fileName,
	}

	cmd := c.CommandContext(ctx, ffprobePath, args...)
	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		var exitErr exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("ffprobe failed for %s (exit code %d): %w\nstderr:\n%s", fileName, exitErr.ExitStatus(), err, stderr.String())
		}
		return nil, fmt.Errorf("ffprobe failed for %s: %w\nstderr:\n%s", fileName, err, stderr.String())
	}
	return stdout.Bytes(), nil
}
