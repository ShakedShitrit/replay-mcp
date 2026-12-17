package clip

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"sort"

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

// When the resume onset cannot be found (the paused picture is not still enough), the telemetry is
// aligned to the video by how the camera moves: the sidecar knows the camera's speed at every sample,
// the video's frame-to-frame change shows the same motion, and the shift that makes them agree is the
// offset. This matters: the OBS timecode alone leaves the video about a second behind the telemetry
// (the capture delay), which cut clips off a second before the goal.

const (
	motionFPS       = 30   // decode rate for the video motion signal
	motionMinLag    = -0.6 // seconds: search range for video time minus telemetry time
	motionMaxLag    = 2.0
	motionMinPeak   = 0.45 // minimum correlation for the result to be trusted
	motionMinMargin = 0.08 // ... and how far it must beat the best correlation at a clearly different lag
)

// lagByMotion returns the shift L (seconds, video time = telemetry time + L) that best lines up the
// video's motion vm (sampled at video time (k+0.5)/fps) with the camera's speed cv (at times ct,
// ascending), with the correlation at that shift and its margin over the best clearly different shift.
func lagByMotion(vm []float64, fps float64, ct, cv []float64, lo, hi float64) (lag, peak, margin float64) {
	interp := func(t float64) (float64, bool) {
		if len(ct) < 2 || t < ct[0] || t > ct[len(ct)-1] {
			return 0, false
		}
		i := sort.SearchFloat64s(ct, t)
		if i == 0 {
			return cv[0], true
		}
		f := (t - ct[i-1]) / (ct[i] - ct[i-1])
		return cv[i-1] + f*(cv[i]-cv[i-1]), true
	}
	type res struct{ lag, c float64 }
	var all []res
	for l := lo; l <= hi+1e-9; l += 1 / fps {
		var a, b []float64
		for k, v := range vm {
			if c, ok := interp((float64(k)+0.5)/fps - l); ok {
				a = append(a, v)
				b = append(b, c)
			}
		}
		if len(a) < 30 {
			continue
		}
		all = append(all, res{l, pearson(a, b)})
	}
	if len(all) == 0 {
		return 0, 0, 0
	}
	best := all[0]
	for _, r := range all {
		if r.c > best.c {
			best = r
		}
	}
	other := -1.0
	for _, r := range all {
		if math.Abs(r.lag-best.lag) > 0.3 && r.c > other {
			other = r.c
		}
	}
	return best.lag, best.c, best.c - other
}

func pearson(a, b []float64) float64 {
	n := float64(len(a))
	var sa, sb float64
	for i := range a {
		sa += a[i]
		sb += b[i]
	}
	ma, mb := sa/n, sb/n
	var cov, va, vb float64
	for i := range a {
		cov += (a[i] - ma) * (b[i] - mb)
		va += (a[i] - ma) * (a[i] - ma)
		vb += (b[i] - mb) * (b[i] - mb)
	}
	if va == 0 || vb == 0 {
		return 0
	}
	return cov / math.Sqrt(va*vb)
}

// cameraSpeed is how fast the camera moved between consecutive samples (hundreds of uu plus degrees per
// second), with the video time (by `base`) of the midpoint of each step.
func cameraSpeed(samples []telemetry.Sample, base telemetry.Sync) (t, v []float64) {
	var prev *telemetry.Sample
	for i := range samples {
		s := &samples[i]
		if s.Cam == nil {
			continue
		}
		if prev != nil && s.Wall > prev.Wall {
			dt := (s.Wall - prev.Wall) / 1000
			var d2 float64
			for k := 0; k < 3; k++ {
				d := s.Cam.Loc[k] - prev.Cam.Loc[k]
				d2 += d * d
			}
			var rot float64
			for k := 0; k < 3; k++ {
				d := math.Mod(s.Cam.Rot[k]-prev.Cam.Rot[k]+540, 360) - 180
				rot += math.Abs(d)
			}
			t = append(t, base.VideoTime((s.Wall+prev.Wall)/2))
			v = append(v, (math.Sqrt(d2)/100+rot)/dt)
		}
		prev = s
	}
	return t, v
}

// cameraSync aligns the telemetry to the raw recording by camera motion and returns the corrected sync.
func (r *Recorder) cameraSync(ctx context.Context, raw string, samples []telemetry.Sample, base telemetry.Sync) (telemetry.Sync, error) {
	cmd := exec.CommandContext(ctx, r.FFmpeg, "-hide_banner", "-loglevel", "error", "-i", raw,
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d", motionFPS, probeW, probeH), "-f", "rawvideo", "-pix_fmt", "gray", "-")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return telemetry.Sync{}, fmt.Errorf("ffmpeg motion probe: %v: %s", err, bytes.TrimSpace(errb.Bytes()))
	}
	vm := frameDiffs(out.Bytes(), probeW*probeH)
	ct, cv := cameraSpeed(samples, base)
	lag, peak, margin := lagByMotion(vm, motionFPS, ct, cv, motionMinLag, motionMaxLag)
	if peak < motionMinPeak || margin < motionMinMargin {
		return telemetry.Sync{}, fmt.Errorf("camera motion does not pin the offset (correlation %.2f, margin %.2f)", peak, margin)
	}
	return telemetry.Sync{
		VideoAt: base.VideoAt + lag, WallAt: base.WallAt,
		Uncertainty: 1000.0 / motionFPS, Method: "camera_motion",
	}, nil
}
