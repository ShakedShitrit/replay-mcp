package clip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// A replay recording always has something moving for most of its length (cars, ball, camera). A recording where
// almost nothing ever changes means OBS captured something else: Rocket League minimized or behind another window,
// a stale game-capture source (hooked to a previous game process), or the main menu. Without this check such a
// recording was reported as a success and looked like a clip of the main menu.
const (
	pictureMovingDiff = 0.1  // mean |Δ| (0-255 grey, 96x54) above which two consecutive frames count as moving
	pictureMinMoving  = 0.05 // share of frames that must be moving
	pictureProbeFPS   = 15
)

// pictureFrozen reports whether a series of frame differences describes a picture that (almost) never moves.
func pictureFrozen(diffs []float64) bool {
	if len(diffs) < 10 {
		return false // too short to judge
	}
	moving := 0
	for _, d := range diffs {
		if d > pictureMovingDiff {
			moving++
		}
	}
	return float64(moving)/float64(len(diffs)) < pictureMinMoving
}

// checkPicture fails when the raw recording shows a frozen picture.
func (r *Recorder) checkPicture(ctx context.Context, raw string) error {
	cmd := exec.CommandContext(ctx, r.FFmpeg, "-hide_banner", "-loglevel", "error", "-i", raw,
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d", pictureProbeFPS, probeW, probeH), "-f", "rawvideo", "-pix_fmt", "gray", "-")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil // cannot judge: never fail a recording because the probe failed
	}
	if pictureFrozen(frameDiffs(out.Bytes(), probeW*probeH)) {
		return errors.New("the recording shows a frozen picture (nothing moved). OBS is not capturing the game: restore the Rocket League window " +
			"(it must not be minimized or covered), and if it still happens open the game-capture source's Properties in OBS and press OK (or hide and show it) so it hooks the running game; then record again")
	}
	return nil
}
