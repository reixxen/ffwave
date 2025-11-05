package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/reixxen/ffwave/pkg/log"
	"github.com/reixxen/ffwave/pkg/transcode"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{}))
	ctx := log.WithLogger(context.Background(), logger)

	filePath := "input.mp3"
	fileName := filepath.Base(filePath)
	fileNameWithoutExt := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	outputDir := filepath.Join("./uploads", fmt.Sprintf("%s_output", fileNameWithoutExt))

	if err := os.MkdirAll(outputDir, os.ModePerm); err != nil {
		panic(err)
	}

	service := transcode.NewTranscoder(transcode.HLS)

	successful, failed := service.Transcode(ctx, filePath, outputDir, fileNameWithoutExt)

	fmt.Printf("Transcoding completed for %s\n", fileNameWithoutExt)
	fmt.Println("Success:", successful)
	fmt.Println("Failed:", failed)
}
