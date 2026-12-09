package library

import (
	"testing"

	"github.com/wnanbei/kino/internal/store"
)

func TestFindSimilarVideos(t *testing.T) {
	const mb = 1024 * 1024

	t.Run("exact duplicate across sources", func(t *testing.T) {
		videos := []store.Video{
			{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "clip.mp4", DurationMS: 32540, Width: 1920, Height: 1080, SizeBytes: 24 * mb, ModifiedAt: 1000, CapturedAt: 1700000000000},
			{ID: "2", SourceID: "s2", ContentURI: "u2", Title: "clip_copy.mp4", DurationMS: 32540, Width: 1920, Height: 1080, SizeBytes: 24 * mb, ModifiedAt: 2000, CapturedAt: 1700000000000},
			{ID: "3", SourceID: "s1", ContentURI: "u3", Title: "other.mp4", DurationMS: 45120, Width: 1920, Height: 1080, SizeBytes: 31 * mb, ModifiedAt: 1000, CapturedAt: 1700000500000},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 1 {
			t.Fatalf("expected 1 group, got %d: %+v", len(groups), groups)
		}
		g := groups[0]
		if g.Confidence != MatchHigh {
			t.Fatalf("expected MatchHigh, got %v", g.Confidence)
		}
		if len(g.Videos) != 2 || g.Videos[0].ContentURI != "u1" || g.Videos[1].ContentURI != "u2" {
			t.Fatalf("expected u1 recommended first (earlier ModifiedAt), got %+v", g.Videos)
		}
		if g.ReclaimableBytes() != 24*mb {
			t.Fatalf("expected 24MB reclaimable, got %d", g.ReclaimableBytes())
		}
	})

	t.Run("compressed copy with same capturedAt and duration keeps higher quality", func(t *testing.T) {
		videos := []store.Video{
			{ID: "1", ContentURI: "u_small", Title: "wechat_compressed.mp4", DurationMS: 41230, Width: 1280, Height: 720, SizeBytes: 8 * mb, ModifiedAt: 500, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u_orig", Title: "VID_original.mp4", DurationMS: 41350, Width: 3840, Height: 2160, SizeBytes: 85 * mb, ModifiedAt: 1000, CapturedAt: 1700000001000},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 1 {
			t.Fatalf("expected 1 group, got %d", len(groups))
		}
		if groups[0].Confidence != MatchHigh {
			t.Fatalf("expected MatchHigh, got %v", groups[0].Confidence)
		}
		if groups[0].Videos[0].ContentURI != "u_orig" {
			t.Fatalf("expected higher-res u_orig recommended first, got %s", groups[0].Videos[0].ContentURI)
		}
	})

	t.Run("start vs end capturedAt discrepancy", func(t *testing.T) {
		// e.g. MediaStore DATE_TAKEN vs mvhd creation_time differing by video duration (30s).
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 30000, SizeBytes: 20 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 30000, SizeBytes: 20 * mb, CapturedAt: 1700000030000},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 1 || groups[0].Confidence != MatchHigh {
			t.Fatalf("expected start-vs-end capture time match, got %+v", groups)
		}
	})

	t.Run("transcoded copy with stripped capturedAt matches on strict duration", func(t *testing.T) {
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "orig.mp4", DurationMS: 25432, Width: 1920, Height: 1080, SizeBytes: 50 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "export.mp4", DurationMS: 25450, Width: 1280, Height: 720, SizeBytes: 12 * mb, CapturedAt: 0},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 1 || groups[0].Confidence != MatchMedium {
			t.Fatalf("expected MatchMedium for stripped-meta transcoded copy, got %+v", groups)
		}
		if groups[0].Videos[0].ContentURI != "u1" {
			t.Fatalf("expected orig u1 kept first, got %s", groups[0].Videos[0].ContentURI)
		}
	})

	t.Run("no false positives on batch copied ModifiedAt or round-second clips", func(t *testing.T) {
		videos := []store.Video{
			// Batch copied at exact same ModifiedAt, no CapturedAt, different durations.
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 12340, SizeBytes: 10 * mb, ModifiedAt: 999999},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 18760, SizeBytes: 10 * mb, ModifiedAt: 999999},
			// Two unrelated 15.000s round-second downloaded clips with different sizes and no CapturedAt.
			{ID: "3", ContentURI: "u3", Title: "dl1.mp4", DurationMS: 15000, Width: 1920, Height: 1080, SizeBytes: 14 * mb, CapturedAt: 0},
			{ID: "4", ContentURI: "u4", Title: "dl2.mp4", DurationMS: 15000, Width: 1920, Height: 1080, SizeBytes: 6 * mb, CapturedAt: 0},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 0 {
			t.Fatalf("expected 0 false-positive groups, got %+v", groups)
		}
	})

	t.Run("single criterion filtering", func(t *testing.T) {
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "v1.mp4", DurationMS: 20000, SizeBytes: 10 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "v2.mp4", DurationMS: 45000, SizeBytes: 22 * mb, CapturedAt: 1700000002000},
		}
		if g := FindSimilarVideos(videos, DefaultSimilarOptions()); len(g) != 0 {
			t.Fatalf("expected no match with all 3 criteria when duration & size differ, got %+v", g)
		}
		gCap := FindSimilarVideos(videos, SimilarOptions{UseCapturedAt: true})
		if len(gCap) != 1 || gCap[0].Confidence != MatchMedium {
			t.Fatalf("expected MatchMedium with UseCapturedAt only, got %+v", gCap)
		}
	})

	t.Run("anchor prevents chain drift", func(t *testing.T) {
		// A matches B (diff 200ms), B matches C (diff 200ms), C matches D (diff 200ms),
		// total A->D diff is 600ms (> 250ms durStrict), so D must not chain into A's cluster.
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 15100, SizeBytes: 30 * mb, Width: 1920, Height: 1080},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 15300, SizeBytes: 20 * mb, Width: 1920, Height: 1080},
			{ID: "3", ContentURI: "u3", Title: "c.mp4", DurationMS: 15500, SizeBytes: 10 * mb, Width: 1920, Height: 1080},
			{ID: "4", ContentURI: "u4", Title: "d.mp4", DurationMS: 15700, SizeBytes: 5 * mb, Width: 1920, Height: 1080},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		for _, g := range groups {
			hasA := false
			hasD := false
			for _, v := range g.Videos {
				if v.ContentURI == "u1" {
					hasA = true
				}
				if v.ContentURI == "u4" {
					hasD = true
				}
			}
			if hasA && hasD {
				t.Fatalf("chain drift occurred: u1 and u4 ended up in same group %+v", g.Videos)
			}
		}
	})
}
