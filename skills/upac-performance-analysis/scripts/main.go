package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"

	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

type frameRow struct {
	Position      int                       `json:"position"`
	ClockEpoch    int                       `json:"clockEpoch"`
	PlayerStartNS string                    `json:"playerStartNs"`
	PlayerEndNS   string                    `json:"playerEndNs"`
	FrameIndex    string                    `json:"frameIndex"`
	Metrics       protocol.FrameData        `json:"metrics"`
	Threads       []protocol.TimelineThread `json:"threads,omitempty"`
	ScreenJPEG    []byte                    `json:"screenJpegBase64,omitempty"`
	ScreenDeltaMs *int64                    `json:"screenDeltaMs,omitempty"`
}

func main() {
	input := flag.String("file", "", "UPAC path")
	start := flag.Int("start", 0, "first zero-based decoded position")
	count := flag.Int("count", 0, "number of positions; 0 means all remaining")
	detail := flag.Bool("detail", false, "include thread sample trees")
	stats := flag.Bool("stats", false, "summarize frame times per clock epoch")
	fps := flag.Float64("fps", 0, "target FPS for -stats; omit for no budget")
	image := flag.Bool("image", false, "include matched screenshot JPEG in detail rows")
	logs := flag.Bool("logs", false, "extract Unity log records as JSONL; -start/-count select log positions")
	metadataOnly := flag.Bool("metadata", false, "print capture handshake and recorded phone information")
	flag.Parse()
	if math.IsNaN(*fps) || math.IsInf(*fps, 0) || *fps < 0 || (*fps != 0 && !*stats) || (*stats && (*detail || *image)) {
		log.Fatal("use -fps with -stats and a finite positive target; -detail and -image are extraction options")
	}
	if *input == "" {
		log.Fatal("-file is required")
	}
	if *logs && (*stats || *image || *detail || *metadataOnly) {
		log.Fatal("use -logs on its own, optionally with -start and -count")
	}
	capture, err := upac.OpenFile(*input, nil)
	if err != nil {
		log.Fatal(err)
	}
	if *logs {
		rows := capture.Logs.Entries
		if *start < 0 || *start > len(rows) || *count < 0 || *count > len(rows)-*start {
			log.Fatalf("invalid range for %d Unity logs", len(rows))
		}
		rows = rows[*start:]
		if *count > 0 {
			rows = rows[:*count]
		}
		enc := json.NewEncoder(os.Stdout)
		for _, row := range rows {
			if err := enc.Encode(row); err != nil {
				log.Fatal(err)
			}
		}
		return
	}
	metadata := map[string]any{
		"sessionId": capture.SessionID, "screenShots": len(capture.Screen.Shots),
		"phone": capture.Phone, "energySamples": len(capture.Energy.Samples), "gpuCounterSamples": len(capture.GPU.Samples), "gpuCounterMetrics": capture.GPU.Metrics, "memory": capture.Memory, "handshake": capture.Handshake, "savedFrames": len(capture.Frames), "notes": capture.Notes, "rawChunks": len(capture.Raw),
		"logCount": len(capture.Logs.Entries), "logsDropped": capture.Logs.Dropped,
	}
	if *metadataOnly {
		if err := json.NewEncoder(os.Stdout).Encode(metadata); err != nil {
			log.Fatal(err)
		}
		return
	}
	frames := capture.Frames
	if len(frames) == 0 && len(capture.Raw) == 0 {
		log.Fatal("该存档没有性能帧，请使用 -metadata 查看其他轨道")
	}
	if len(frames) == 0 {
		frames, err = unityprofiler.ReplayFrames(capture.Raw)
	}
	if err != nil {
		log.Fatal(err)
	}
	if *start < 0 || *start >= len(frames) || *count < 0 || *count > len(frames)-*start {
		log.Fatalf("invalid range for %d decoded frames", len(frames))
	}
	end := len(frames)
	if *count > 0 {
		end = *start + *count
	}
	encoder := json.NewEncoder(os.Stdout)
	if *stats {
		if err := encoder.Encode(frameStats(frames[*start:end], *start, *fps)); err != nil {
			log.Fatal(err)
		}
		return
	}
	metadata["kind"] = "capture"
	metadata["decodedFrames"] = len(frames)
	metadata["start"], metadata["endExclusive"] = *start, end
	if err := encoder.Encode(metadata); err != nil {
		log.Fatal(err)
	}
	for position := *start; position < end; position++ {
		frame := frames[position]
		row := frameRow{
			Position: position, ClockEpoch: frame.ClockEpoch, Metrics: frame.Summary,
			PlayerStartNS: fmt.Sprint(frame.PlayerStartNS), PlayerEndNS: fmt.Sprint(frame.PlayerEndNS),
			FrameIndex: fmt.Sprint(frame.Summary.FrameIndex),
		}
		if *detail || *image {
			if frame, err = frame.Load(); err != nil {
				log.Fatal(err)
			}
			row.Threads = frame.TimelineThreads()
			if frame.PlayerEndNS > frame.PlayerStartNS {
				if shot, delta, ok := capture.Screen.Nearest(frame.ClockEpoch, frame.PlayerEndNS); ok {
					row.ScreenDeltaMs = &delta
					if *image {
						row.ScreenJPEG = shot.JPEG
					}
				}
			}
		}
		if err := encoder.Encode(row); err != nil {
			log.Fatal(err)
		}
	}
}
