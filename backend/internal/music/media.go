package music

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// probeResult is the slice of ffprobe output this package needs: the first audio
// stream's format plus the container duration.
type probeResult struct {
	SampleRate int
	Channels   int
	Duration   float64
}

// probeAudio reads sample rate, channel count and duration of a file.
func probeAudio(ctx context.Context, ffprobe, path string) (probeResult, error) {
	cmd := exec.CommandContext(ctx, ffprobe,
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "stream=sample_rate,channels,duration",
		"-show_entries", "format=duration",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return probeResult{}, fmt.Errorf("ffprobe gagal: %w%s", err, stderrTail(err))
	}
	var raw struct {
		Streams []struct {
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
			Duration   string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return probeResult{}, fmt.Errorf("ffprobe mengembalikan JSON yang tidak dikenal: %w", err)
	}
	var p probeResult
	if len(raw.Streams) > 0 {
		s := raw.Streams[0]
		p.SampleRate, _ = strconv.Atoi(s.SampleRate)
		p.Channels = s.Channels
		p.Duration, _ = strconv.ParseFloat(s.Duration, 64)
	}
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil && d > 0 {
		p.Duration = d
	}
	if p.SampleRate <= 0 {
		return p, fmt.Errorf("file tidak punya stream audio")
	}
	return p, nil
}

// download pulls the best audio track of url into outTemplate and returns the title and
// the duration the site reports. The written file is found by the caller: --print cannot
// name it, because %(filepath)s is still NA when the template is rendered.
func download(ctx context.Context, ytdlp, url, outTemplate string) (title string, duration float64, err error) {
	cmd := exec.CommandContext(ctx, ytdlp,
		"--no-playlist",
		"--no-warnings",
		"--no-progress",
		// --print implies --simulate, which would download nothing: force the download.
		"--no-simulate",
		"-f", "bestaudio/best",
		"-o", outTemplate,
		// one line, unit-separated: title and duration
		"--print", "%(title)s\x1f%(duration)s",
		"--",
		url,
	)
	out, err := cmd.Output()
	if err != nil {
		return "", 0, fmt.Errorf("yt-dlp gagal: %w%s", err, stderrTail(err))
	}
	// --print writes after the download; take the last non-empty line.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 2)
		title = strings.TrimSpace(parts[0])
		if len(parts) > 1 {
			duration, _ = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		}
		break
	}
	return title, duration, nil
}

// convert re-encodes in into out at the given speed and gain. It uses asetrate, not
// atempo: the playback rate changes and the pitch rises with it, exactly like the
// Sound.PlaybackSpeed slider in Roblox works.
func convert(ctx context.Context, ffmpeg, in, out string, srcRate int, speed, gainDB float64) error {
	newRate := int(float64(srcRate)*speed + 0.5)
	if newRate < 1000 {
		newRate = 1000
	}
	filter := fmt.Sprintf("asetrate=%d,aresample=%d,volume=%sdB", newRate, OutputSampleRate, trimFloat(gainDB))
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", in,
		"-vn",
		"-filter:a", filter,
		"-ar", strconv.Itoa(OutputSampleRate),
		"-ac", "2",
		"-c:a", "libmp3lame",
		"-b:a", OutputBitrate,
		out,
	)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg gagal: %w (%s)", err, lastLine(string(b)))
	}
	return nil
}

// splitForRoblox cuts one mp3 into parts that each stay under the 7 minute limit.
func splitForRoblox(ctx context.Context, ffmpeg, in, outTemplate string) error {
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", in,
		"-f", "segment",
		"-segment_time", strconv.Itoa(SplitSeconds),
		// ffmpeg numbers segments from 0 by default; start at 1 so part01 == Part 1/3
		"-segment_start_number", "1",
		"-reset_timestamps", "1",
		"-vn",
		"-ar", strconv.Itoa(OutputSampleRate),
		"-ac", "2",
		"-c:a", "libmp3lame",
		"-b:a", OutputBitrate,
		outTemplate,
	)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg (split) gagal: %w (%s)", err, lastLine(string(b)))
	}
	return nil
}

// stderrTail returns the tail of a failed command's stderr for error messages.
func stderrTail(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 {
		return ": " + lastLine(string(ee.Stderr))
	}
	return ""
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			if len(t) > 300 {
				t = t[:300] + "..."
			}
			return t
		}
	}
	return ""
}

// trimFloat prints 2.4 as "2.4" and -5 as "-5" (no trailing zeros).
func trimFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// slug turns a title into an ASCII file name fragment.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	if out == "" {
		out = "track"
	}
	return out
}

// fileExists is a tiny helper for the split cleanup.
func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
