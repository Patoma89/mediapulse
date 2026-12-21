package queue

import (
	"context"
	"testing"

	"mediapulse/internal/ffmpeg"
	"mediapulse/internal/presets"
)

func TestAddFilesRequiresReadyBinaries(t *testing.T) {
	mgr := NewManager(ffmpeg.Binaries{Ready: false}, ffmpeg.HardwareInfo{}, nil, Events{})
	added, errs := mgr.AddFiles(context.Background(), []string{"clip.mp4"}, presets.DefaultOptions(presets.PresetDiscord10MB))
	if len(added) != 0 || len(errs) == 0 {
		t.Fatalf("expected error when binaries not ready, got added=%d errs=%v", len(added), errs)
	}
}

func TestQueueMutationsAndOrderedEvents(t *testing.T) {
	var snapshots []int
	mgr := NewManager(
		ffmpeg.Binaries{Ready: true},
		ffmpeg.HardwareInfo{Recommended: "cpu"},
		nil,
		Events{
			OnState: func(st QueueState) {
				snapshots = append(snapshots, len(st.Jobs))
			},
		},
	)

	mgr.jobs = []Job{
		{
			ID:     "job-1",
			Info:   ffmpeg.MediaInfo{Path: `C:\clips\a.mp4`, FileName: "a.mp4", DurationSec: 10, HasVideo: true, VideoCodec: "h264"},
			Options: presets.DefaultOptions(presets.PresetDiscord10MB),
			Status: StatusQueued,
		},
		{
			ID:     "job-2",
			Info:   ffmpeg.MediaInfo{Path: `C:\clips\b.mp4`, FileName: "b.mp4", DurationSec: 10, HasVideo: true, VideoCodec: "h264"},
			Options: presets.DefaultOptions(presets.PresetDiscord10MB),
			Status: StatusDone,
		},
		{
			ID:     "job-3",
			Info:   ffmpeg.MediaInfo{Path: `C:\clips\c.mp4`, FileName: "c.mp4", DurationSec: 10, HasVideo: true, VideoCodec: "h264"},
			Options: presets.DefaultOptions(presets.PresetDiscord10MB),
			Status: StatusError,
			Error:  "boom",
		},
	}

	// UpdateJobOptions synchronously emits state
	tvOpts := presets.DefaultOptions(presets.PresetTVSmart)
	if err := mgr.UpdateJobOptions("job-1", tvOpts); err != nil {
		t.Fatalf("UpdateJobOptions failed: %v", err)
	}
	if st := mgr.State(); st.Jobs[0].Options.PresetID != presets.PresetTVSmart {
		t.Fatalf("expected job-1 preset tv_smart, got %s", st.Jobs[0].Options.PresetID)
	}

	// ApplyOptionsToQueued updates only queued jobs
	waOpts := presets.DefaultOptions(presets.PresetWhatsApp)
	mgr.ApplyOptionsToQueued(waOpts)
	if st := mgr.State(); st.Jobs[0].Options.PresetID != presets.PresetWhatsApp || st.Jobs[1].Options.PresetID != presets.PresetDiscord10MB {
		t.Fatalf("ApplyOptionsToQueued did not scope to queued jobs: %+v", st.Jobs)
	}

	// RetryJob moves errored job back to queued
	mgr.RetryJob("job-3")
	if st := mgr.State(); st.Jobs[2].Status != StatusQueued || st.Jobs[2].Error != "" {
		t.Fatalf("RetryJob failed: %+v", st.Jobs[2])
	}

	// ClearCompleted removes done job only (job-1 and job-3 are queued)
	mgr.ClearCompleted()
	if st := mgr.State(); len(st.Jobs) != 2 {
		t.Fatalf("expected 2 jobs after ClearCompleted, got %d", len(st.Jobs))
	}

	// RemoveJob synchronously emits state with updated count
	if err := mgr.RemoveJob("job-1"); err != nil {
		t.Fatalf("RemoveJob failed: %v", err)
	}
	if st := mgr.State(); len(st.Jobs) != 1 || st.Jobs[0].ID != "job-3" {
		t.Fatalf("expected only job-3 remaining, got %+v", st.Jobs)
	}

	// Verify exact synchronous event ordering: 3 (update), 3 (apply), 3 (retry), 2 (clear), 1 (remove)
	want := []int{3, 3, 3, 2, 1}
	if len(snapshots) != len(want) {
		t.Fatalf("snapshot count=%d, want %d (got %v)", len(snapshots), len(want), snapshots)
	}
	for i := range want {
		if snapshots[i] != want[i] {
			t.Fatalf("snapshot[%d]=%d, want %d (all: %v)", i, snapshots[i], want[i], snapshots)
		}
	}
}
