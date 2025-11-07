package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/reixxen/ffwave/pkg/exec"
	"github.com/reixxen/ffwave/pkg/log"
	"github.com/reixxen/ffwave/pkg/transcoder"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		AddSource: false,
	}))
	ctx := log.WithLogger(context.Background(), logger)

	inputFile := "input.mp3"
	outputDir := "output"

	ffclient, err := transcoder.NewFFmpegClient(exec.New())
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	transcoder := transcoder.New(ffclient, transcoder.FormatHLS, transcoder.CodecAAC)

	summary, err := transcoder.Transcode(ctx, inputFile, outputDir)
	if err != nil {
		logger.Error("transcoding failed",
			slog.String("error", err.Error()),
			slog.Int("success_count", len(summary.Success)),
			slog.Int("failed_count", len(summary.Failed)),
		)
		os.Exit(1)
	}
}
