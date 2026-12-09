package clip

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"

	"github.com/ShakedShitrit/replay-mcp/internal/telemetry"
)

// The OBS timecode says when a frame was encoded, not when the game drew it; the
// capture pipeline adds a machine-dependent delay (measured from ~0.2 s to over
// 1 s). So the recording is synced on something visible instead: the replay is
// paused when recording starts, which gives perfectly still frames, and the first
// video frame that changes is the first frame the game drew after unpausing. The
// telemetry sample of that frame carries the plugin wall time.

const (
	probeW       = 96
	probeH       = 54
	stillDiff    = 0.05  // mean |Δ| (0-255 grey) below which consecutive frames are identical
	motionDiff   = 0.075 // mean |Δ| over the onset window above which the picture is moving
	onsetWindow  = 4     // diffs averaged to tell sustained motion from an encoder blip
	minStillRun  = 10    // still frames required before the onset
	probeTailSec = 3.0   // decode this far past the OBS-timecode estimate
)

// resumeWall returns the wall time of the first sample after playback resumed.
func resumeWall(samples []telemetry.Sample) (float64, bool) {
	if len(samples) == 0 {
		return 0, false
	}
	for _, s := range samples[1:] {
		if s.Frame != samples[0].Frame {
			return s.Wall, true
		}
	}
	return 0, false
}

// locateResume finds the resume in the raw recording and returns the sync it gives.
// approx is the resume's video time by the OBS timecode.
func (r *Recorder) locateResume(ctx context.Context, raw string, wall, approx float64) (telemetry.Sync, error) {
	// Decode from the start (OBS files are constant frame rate from 0) at a tiny size.
	limit := approx + probeTailSec
	cmd := exec.CommandContext(ctx, r.FFmpeg, "-hide_banner", "-loglevel", "error", "-i", raw,
		"-t", fmt.Sprintf("%.3f", limit), "-vf", fmt.Sprintf("fps=%d,scale=%d:%d", r.FPS, probeW, probeH),
		"-f", "rawvideo", "-pix_fmt", "gray", "-")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return telemetry.Sync{}, fmt.Errorf("ffmpeg probe: %v: %s", err, bytes.TrimSpace(errb.Bytes()))
	}
	i, ok := motionOnset(frameDiffs(out.Bytes(), probeW*probeH))
	if !ok {
		return telemetry.Sync{}, fmt.Errorf("no still-then-moving transition in the first %.1f s of the recording", limit)
	}
	frame := 1 / float64(r.FPS)
	return telemetry.Sync{
		// The game frame was drawn somewhere within the video frame before frame i.
		VideoAt: float64(i)*frame - frame/2, WallAt: wall,
		Uncertainty: 500 * frame,
		Method:      "resume_onset",
	}, nil
}

// frameDiffs returns, for each grey frame after the first, its mean absolute
// difference from the previous one; diffs[k] compares frames k and k+1.
func frameDiffs(data []byte, pixels int) []float64 {
	var diffs []float64
	for off := pixels; off+pixels <= len(data); off += pixels {
		sum := 0
		for p := off; p < off+pixels; p++ {
			d := int(data[p]) - int(data[p-pixels])
			if d < 0 {
				d = -d
			}
			sum += d
		}
		diffs = append(diffs, float64(sum)/float64(pixels))
	}
	return diffs
}

// motionOnset returns the index of the first frame that moved after a still run.
// Motion only has to be sustained, not large: under a held camera, resuming moves
// just the cars and ball, which can be a small part of the picture.
func motionOnset(diffs []float64) (int, bool) {
	still := 0
	for k, d := range diffs {
		if d < stillDiff {
			still++
			continue
		}
		if still >= minStillRun {
			w := diffs[k:min(k+onsetWindow, len(diffs))]
			sum := 0.0
			for _, x := range w {
				sum += x
			}
			if sum/float64(len(w)) > motionDiff {
				return k + 1, true
			}
		}
		still = 0
	}
	return 0, false
}
