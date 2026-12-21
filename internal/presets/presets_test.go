package presets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediapulse/internal/ffmpeg"
)

func sampleHW(hasNVENC bool) ffmpeg.HardwareInfo {
	return ffmpeg.HardwareInfo{
		GPUName: "NVIDIA GeForce RTX 3090",
		Encoders: []ffmpeg.EncoderCapability{
			{Name: "h264_nvenc", Codec: "h264", Backend: "nvenc", Available: hasNVENC},
			{Name: "hevc_nvenc", Codec: "hevc", Backend: "nvenc", Available: hasNVENC},
			{Name: "libx264", Codec: "h264", Backend: "cpu", Available: true},
			{Name: "libx265", Codec: "hevc", Backend: "cpu", Available: true},
		},
		Recommended: map[bool]string{true: "nvenc", false: "cpu"}[hasNVENC],
	}
}

func TestCalculateTargetBitrate(t *testing.T) {
	// 30s clip targeting 10 MB should comfortably fit under 10 MB
	b := CalculateTargetBitrate(30, 10, false)
	if b.AudioBitrateKbps != 128 {
		t.Fatalf("expected 128k audio for 30s clip, got %d", b.AudioBitrateKbps)
	}
	// Total budget: 10 * 1024 * 1024 * 8 * 0.95 / 30 / 1000 = ~2656 kbps total -> ~2528 kbps video
	if b.VideoBitrateKbps < 2300 || b.VideoBitrateKbps > 2700 {
		t.Fatalf("unexpected video bitrate for 30s/10MB: %d", b.VideoBitrateKbps)
	}
	if b.Warning != "" {
		t.Fatalf("did not expect warning for 30s/10MB, got %q", b.Warning)
	}

	// Very long 600s clip for 10 MB should clamp at minimum 120 kbps and warn
	longB := CalculateTargetBitrate(600, 10, false)
	if longB.VideoBitrateKbps != 120 {
		t.Fatalf("expected min clamp 120 kbps, got %d", longB.VideoBitrateKbps)
	}
	if longB.Warning == "" {
		t.Fatalf("expected warning for 600s/10MB")
	}

	// Muted clip assigns 0 audio bitrate
	muted := CalculateTargetBitrate(60, 10, true)
	if muted.AudioBitrateKbps != 0 {
		t.Fatalf("expected 0 audio bitrate when muted, got %d", muted.AudioBitrateKbps)
	}
}

func TestAnalyzeTVStrategy(t *testing.T) {
	opts := DefaultOptions(PresetTVSmart)

	// Case 1: H.264 8-bit + AAC MKV -> instant remux
	mkvH264 := ffmpeg.MediaInfo{
		HasVideo:    true,
		VideoCodec:  "h264",
		PixelFormat: "yuv420p",
		HasAudio:    true,
		AudioCodec:  "aac",
	}
	st1 := AnalyzeTVStrategy(mkvH264, opts)
	if st1.Mode != "remux" {
		t.Fatalf("expected remux, got %s (%s)", st1.Mode, st1.Reason)
	}

	// Case 2: H.264 8-bit + DTS audio -> audio_only
	mkvDTS := mkvH264
	mkvDTS.AudioCodec = "dts"
	st2 := AnalyzeTVStrategy(mkvDTS, opts)
	if st2.Mode != "audio_only" {
		t.Fatalf("expected audio_only, got %s", st2.Mode)
	}

	// Case 3: HEVC 10-bit -> full transcode
	mkvHEVC := ffmpeg.MediaInfo{
		HasVideo:    true,
		VideoCodec:  "hevc",
		PixelFormat: "yuv420p10le",
		HasAudio:    true,
		AudioCodec:  "aac",
	}
	st3 := AnalyzeTVStrategy(mkvHEVC, opts)
	if st3.Mode != "transcode" {
		t.Fatalf("expected transcode for HEVC 10-bit, got %s", st3.Mode)
	}

	// Case 4: H.264 with resolution change -> transcode
	opts720 := opts
	opts720.Resolution = "720p"
	st4 := AnalyzeTVStrategy(mkvH264, opts720)
	if st4.Mode != "transcode" {
		t.Fatalf("expected transcode when scaling, got %s", st4.Mode)
	}
}

func TestBuildPlanVariants(t *testing.T) {
	info := ffmpeg.MediaInfo{
		Path:        `C:\clips\gameplay.mkv`,
		FileName:    "gameplay.mkv",
		SizeBytes:   80 * 1024 * 1024,
		DurationSec: 45,
		HasVideo:    true,
		VideoCodec:  "hevc",
		PixelFormat: "yuv420p",
		Width:       1920,
		Height:      1080,
		HasAudio:    true,
		AudioCodec:  "opus",
	}

	// Discord 10MB on RTX NVENC -> single command with multipass fullres
	dOpts := DefaultOptions(PresetDiscord10MB)
	dPlan := BuildPlan(info, dOpts, sampleHW(true), `C:\clips\gameplay_discord10mb.mp4`, "")
	if dPlan.UsesTwoPass {
		t.Fatalf("NVENC should use single command multipass, not 2-pass files")
	}
	if dPlan.EffectiveEncoder != "h264_nvenc" {
		t.Fatalf("expected h264_nvenc, got %s", dPlan.EffectiveEncoder)
	}
	joined := strings.Join(dPlan.SingleArgs, " ")
	if !strings.Contains(joined, "-multipass fullres") {
		t.Fatalf("expected -multipass fullres in NVENC args: %s", joined)
	}

	// Discord 10MB on CPU -> 2-pass args
	cpuPlan := BuildPlan(info, dOpts, sampleHW(false), `C:\clips\gameplay_discord10mb.mp4`, "passlog_1")
	if !cpuPlan.UsesTwoPass || len(cpuPlan.Pass1Args) == 0 || len(cpuPlan.Pass2Args) == 0 {
		t.Fatalf("CPU target size must use 2-pass")
	}
	if cpuPlan.EffectiveEncoder != "libx264" {
		t.Fatalf("expected libx264, got %s", cpuPlan.EffectiveEncoder)
	}

	// WhatsApp -> enforces yuv420p + faststart + aac
	wOpts := DefaultOptions(PresetWhatsApp)
	wOpts.Rotation = 90
	wOpts.Mute = true
	wPlan := BuildPlan(info, wOpts, sampleHW(true), `C:\clips\gameplay_whatsapp.mp4`, "")
	wJoined := strings.Join(wPlan.SingleArgs, " ")
	if !strings.Contains(wJoined, "transpose=1") || !strings.Contains(wJoined, "-an") || !strings.Contains(wJoined, "+faststart") {
		t.Fatalf("WhatsApp args missing expected flags: %s", wJoined)
	}

	// Audio extract -> -vn and libmp3lame
	aOpts := DefaultOptions(PresetAudioOnly)
	aOpts.TrimStartSec = 5
	aOpts.TrimEndSec = 20
	aPlan := BuildPlan(info, aOpts, sampleHW(true), `C:\clips\gameplay_audio.mp3`, "")
	aJoined := strings.Join(aPlan.SingleArgs, " ")
	if !strings.Contains(aJoined, "-vn") || !strings.Contains(aJoined, "libmp3lame") || !strings.Contains(aJoined, "-ss 5.000") {
		t.Fatalf("Audio extract args missing expected flags: %s", aJoined)
	}
	if aPlan.EffectiveDurationSec != 15 {
		t.Fatalf("expected 15s effective duration, got %.2f", aPlan.EffectiveDurationSec)
	}
}

func TestBuildOutputPathDeduplication(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "video.mkv")
	if err := os.WriteFile(inPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := DefaultOptions(PresetTVSmart)
	p1 := BuildOutputPath(inPath, opts)
	if filepath.Base(p1) != "video_tv.mp4" {
		t.Fatalf("expected video_tv.mp4, got %s", filepath.Base(p1))
	}
	if err := os.WriteFile(p1, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	p2 := BuildOutputPath(inPath, opts)
	if filepath.Base(p2) != "video_tv_2.mp4" {
		t.Fatalf("expected video_tv_2.mp4, got %s", filepath.Base(p2))
	}
}

func TestDownscale720pReducesBitrateAndKeeps2011TVCompat(t *testing.T) {
	// 1. 1080p H.264 5000 kbps with TV Smart + 720p on NVENC
	src1080 := ffmpeg.MediaInfo{
		Path:             `C:\movies\movie.mkv`,
		FileName:         "movie.mkv",
		SizeBytes:        3000 * 1024 * 1024,
		DurationSec:      4800,
		BitrateKbps:      5192,
		HasVideo:         true,
		VideoCodec:       "h264",
		PixelFormat:      "yuv420p",
		Width:            1920,
		Height:           1080,
		FPS:              24,
		HasAudio:         true,
		AudioCodec:       "ac3",
		AudioChannels:    6,
		AudioBitrateKbps: 192,
	}
	tv720 := DefaultOptions(PresetTVSmart)
	tv720.Resolution = "720p"

	plan := BuildPlan(src1080, tv720, sampleHW(true), `C:\movies\movie_tv.mp4`, "")
	joined := strings.Join(plan.SingleArgs, " ")

	if !strings.Contains(joined, "-cq 23") {
		t.Fatalf("expected calibrated NVENC -cq 23 for TV Smart, got args: %s", joined)
	}
	if !strings.Contains(joined, "-maxrate") || !strings.Contains(joined, "-bufsize") {
		t.Fatalf("expected -maxrate and -bufsize cap on 720p NVENC, got args: %s", joined)
	}
	if plan.VideoBitrateKbps <= 0 || plan.VideoBitrateKbps > 3200 {
		t.Fatalf("expected 720p video bitrate cap in (0, 3200], got %d", plan.VideoBitrateKbps)
	}
	expectedScale := `scale=min(iw\,1280):min(ih\,720):force_original_aspect_ratio=decrease:force_divisible_by=2`
	if !strings.Contains(joined, expectedScale) {
		t.Fatalf("expected bounding-box 720p scale filter %q in args: %s", expectedScale, joined)
	}
	for _, flag := range []string{"-profile:v main", "-level:v 4.1", "-pix_fmt yuv420p", "-c:a aac", "-ac 2", "-ar 48000", "-sn", "-dn", "+faststart"} {
		if !strings.Contains(joined, flag) {
			t.Fatalf("missing 2011 TV compatibility flag %q in args: %s", flag, joined)
		}
	}

	// 2. 1080p HEVC already-compressed (2000 kbps) with TV Smart + 720p -> still smaller than original
	srcHEVC := src1080
	srcHEVC.VideoCodec = "hevc"
	srcHEVC.BitrateKbps = 2000
	srcHEVC.AudioBitrateKbps = 128
	srcHEVC.AudioChannels = 2
	planHEVC := BuildPlan(srcHEVC, tv720, sampleHW(true), `C:\movies\movie_tv.mp4`, "")
	if planHEVC.VideoBitrateKbps <= 0 || planHEVC.VideoBitrateKbps >= 2000 {
		t.Fatalf("expected 720p cap below 2000 kbps for already-compressed 1080p HEVC, got %d", planHEVC.VideoBitrateKbps)
	}

	// 3. 2.39:1 cinema 1920x800 with 720p -> scales down to 1280x532 (not 1728x720)
	dstW, dstH, _ := scaledDimensions(1920, 800, "720p")
	if dstW != 1280 || dstH != 532 {
		t.Fatalf("expected 1920x800 -> 1280x532 under 720p box, got %dx%d", dstW, dstH)
	}

	// 4. Audio anti-bloat: 96k stereo source stays at 96k instead of inflating to 128k/192k
	srcLowAudio := src1080
	srcLowAudio.AudioCodec = "aac"
	srcLowAudio.AudioChannels = 2
	srcLowAudio.AudioBitrateKbps = 96
	planLowAudio := BuildPlan(srcLowAudio, tv720, sampleHW(true), `C:\movies\movie_tv.mp4`, "")
	if planLowAudio.AudioBitrateKbps != 96 {
		t.Fatalf("expected audio bitrate capped at source 96 kbps, got %d", planLowAudio.AudioBitrateKbps)
	}

	// 5. Custom CRF 18 at original resolution stays uncapped
	customHigh := DefaultOptions(PresetCustom)
	customHigh.QualityCRF = 18
	customHigh.Resolution = "original"
	planCustom := BuildPlan(src1080, customHigh, sampleHW(true), `C:\movies\movie_converted.mp4`, "")
	if planCustom.VideoBitrateKbps != 0 {
		t.Fatalf("expected uncapped VideoBitrateKbps=0 for Custom CRF 18 original res, got %d", planCustom.VideoBitrateKbps)
	}
}

func TestTargetSizeMovieKeeps128kAudioAnd2011TVCompat(t *testing.T) {
	movie := ffmpeg.MediaInfo{
		Path:             `C:\movies\film.mkv`,
		FileName:         "film.mkv",
		SizeBytes:        3000 * 1024 * 1024,
		DurationSec:      7200,
		BitrateKbps:      3400,
		HasVideo:         true,
		VideoCodec:       "h264",
		PixelFormat:      "yuv420p",
		Width:            1920,
		Height:           1080,
		FPS:              24,
		HasAudio:         true,
		AudioCodec:       "dts",
		AudioChannels:    6,
		AudioBitrateKbps: 768,
	}

	opts := DefaultOptions(PresetTargetSize)
	opts.TargetSizeMB = 1500
	opts.Resolution = "720p"

	plan := BuildPlan(movie, opts, sampleHW(true), `C:\movies\film_1500mb.mp4`, "")
	if plan.AudioBitrateKbps != 128 {
		t.Fatalf("expected 128 kbps audio for 1500 MB movie, got %d", plan.AudioBitrateKbps)
	}
	if plan.VideoBitrateKbps < 1400 || plan.VideoBitrateKbps > 1700 {
		t.Fatalf("expected video bitrate in [1400, 1700], got %d", plan.VideoBitrateKbps)
	}

	joined := strings.Join(plan.SingleArgs, " ")
	for _, flag := range []string{"-profile:v main", "-level:v 4.1", "-ar 48000", "-sn", "-dn", "+faststart", "-multipass fullres"} {
		if !strings.Contains(joined, flag) {
			t.Fatalf("missing expected Target Size movie flag %q in args: %s", flag, joined)
		}
	}
}

func TestWebMHonorsQualityCRFAndTVRemuxStripsSubs(t *testing.T) {
	src := ffmpeg.MediaInfo{
		Path:        `C:\clips\sample.mkv`,
		FileName:    "sample.mkv",
		SizeBytes:   20 * 1024 * 1024,
		DurationSec: 40,
		HasVideo:    true,
		VideoCodec:  "h264",
		PixelFormat: "yuv420p",
		Width:       1280,
		Height:      720,
		HasAudio:    true,
		AudioCodec:  "aac",
	}

	// Custom WEBM CRF 20 -> VP9 CRF 27
	wOpts := DefaultOptions(PresetCustom)
	wOpts.OutputFormat = "webm"
	wOpts.QualityCRF = 20
	wPlan := BuildPlan(src, wOpts, sampleHW(true), `C:\clips\sample.webm`, "")
	wJoined := strings.Join(wPlan.SingleArgs, " ")
	if !strings.Contains(wJoined, "-c:v libvpx-vp9 -crf 27") {
		t.Fatalf("expected WEBM to honor QualityCRF=20 (VP9 -crf 27), got args: %s", wJoined)
	}

	// Smart TV remux strips subtitles/data and scales estimated size when trimmed
	tvOpts := DefaultOptions(PresetTVSmart)
	tvOpts.TrimStartSec = 10
	tvOpts.TrimEndSec = 30
	tvPlan := BuildPlan(src, tvOpts, sampleHW(true), `C:\clips\sample_tv.mp4`, "")
	tvJoined := strings.Join(tvPlan.SingleArgs, " ")
	for _, flag := range []string{"-sn", "-dn", "+faststart"} {
		if !strings.Contains(tvJoined, flag) {
			t.Fatalf("expected Smart TV remux flag %q, got args: %s", flag, tvJoined)
		}
	}
	if tvPlan.EstimatedSizeMB < 9.5 || tvPlan.EstimatedSizeMB > 10.5 {
		t.Fatalf("expected trimmed remux estimate ~10 MB, got %.2f MB", tvPlan.EstimatedSizeMB)
	}
}
