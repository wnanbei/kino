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

	t.Run("default requires all four criteria; unchecking size and resolution widens to compressed copy", func(t *testing.T) {
		videos := []store.Video{
			{ID: "1", ContentURI: "u_small", Title: "wechat_compressed.mp4", DurationMS: 41230, Width: 1280, Height: 720, SizeBytes: 8 * mb, ModifiedAt: 500, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u_orig", Title: "VID_original.mp4", DurationMS: 41350, Width: 3840, Height: 2160, SizeBytes: 85 * mb, ModifiedAt: 1000, CapturedAt: 1700000001000},
		}
		// Default (all 4 enabled): size & resolution differ -> must NOT match.
		if g := FindSimilarVideos(videos, DefaultSimilarOptions()); len(g) != 0 {
			t.Fatalf("expected 0 groups when all 4 criteria required, got %+v", g)
		}
		// Unchecking only UseSize still requires resolution -> must NOT match.
		if g := FindSimilarVideos(videos, SimilarOptions{UseCapturedAt: true, UseDuration: true, UseResolution: true}); len(g) != 0 {
			t.Fatalf("expected 0 groups when resolution still enabled and differs, got %+v", g)
		}

		// Uncheck both UseSize and UseResolution -> widens to catch compressed copy while recommending higher-res original.
		groups := FindSimilarVideos(videos, SimilarOptions{UseCapturedAt: true, UseDuration: true})
		if len(groups) != 1 {
			t.Fatalf("expected 1 group when UseSize=false and UseResolution=false, got %d", len(groups))
		}
		if groups[0].Confidence != MatchHigh {
			t.Fatalf("expected MatchHigh, got %v", groups[0].Confidence)
		}
		if groups[0].Videos[0].ContentURI != "u_orig" {
			t.Fatalf("expected higher-res u_orig recommended first, got %s", groups[0].Videos[0].ContentURI)
		}
	})

	t.Run("resolution criterion matches rotated dimensions and rejects different resolutions", func(t *testing.T) {
		diffRes := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "1080p.mp4", DurationMS: 30000, Width: 1920, Height: 1080, SizeBytes: 20 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "720p.mp4", DurationMS: 30000, Width: 1280, Height: 720, SizeBytes: 20 * mb, CapturedAt: 1700000000000},
		}
		if g := FindSimilarVideos(diffRes, DefaultSimilarOptions()); len(g) != 0 {
			t.Fatalf("expected 0 groups when resolution differs under default 4-way AND, got %+v", g)
		}
		if g := FindSimilarVideos(diffRes, SimilarOptions{UseCapturedAt: true, UseDuration: true, UseSize: true}); len(g) != 1 {
			t.Fatalf("expected 1 group when UseResolution=false, got %d", len(g))
		}
		gResOnly := FindSimilarVideos([]store.Video{
			{ID: "1", ContentURI: "u1", Title: "a.mp4", Width: 1920, Height: 1080},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", Width: 1080, Height: 1920},
		}, SimilarOptions{UseResolution: true})
		if len(gResOnly) != 1 || gResOnly[0].Confidence != MatchMedium || gResOnly[0].Reason != "视频分辨率一致" {
			t.Fatalf("expected rotated 1920x1080/1080x1920 match under UseResolution only, got %+v", gResOnly)
		}
	})

	t.Run("start vs end capturedAt discrepancy with rotated resolution", func(t *testing.T) {
		// MediaStore DATE_TAKEN vs mvhd creation_time differing by video duration (30s).
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 30000, Width: 1920, Height: 1080, SizeBytes: 20 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 30000, Width: 1080, Height: 1920, SizeBytes: 20 * mb, CapturedAt: 1700000030000},
		}
		groups := FindSimilarVideos(videos, DefaultSimilarOptions())
		if len(groups) != 1 || groups[0].Confidence != MatchHigh {
			t.Fatalf("expected start-vs-end capture time match, got %+v", groups)
		}
	})

	t.Run("unchecking capturedAt widens to stripped-metadata duplicates and transcoded copies", func(t *testing.T) {
		sameSize := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "orig.mp4", DurationMS: 25432, Width: 1920, Height: 1080, SizeBytes: 50 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "stripped.mp4", DurationMS: 25450, Width: 1920, Height: 1080, SizeBytes: 50 * mb, CapturedAt: 0},
		}
		// Default (all 3): u2 has CapturedAt=0 -> must NOT match.
		if g := FindSimilarVideos(sameSize, DefaultSimilarOptions()); len(g) != 0 {
			t.Fatalf("expected 0 groups when CapturedAt missing under default AND, got %+v", g)
		}
		// Uncheck UseCapturedAt (duration + size): matches.
		gDurSize := FindSimilarVideos(sameSize, SimilarOptions{UseDuration: true, UseSize: true})
		if len(gDurSize) != 1 || gDurSize[0].Confidence != MatchHigh {
			t.Fatalf("expected MatchHigh when UseCapturedAt=false, got %+v", gDurSize)
		}

		// Transcoded copy with stripped CapturedAt AND different size: matches only when both UseCapturedAt and UseSize are off.
		transcoded := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "orig.mp4", DurationMS: 25432, Width: 1920, Height: 1080, SizeBytes: 50 * mb, CapturedAt: 1700000000000},
			{ID: "2", ContentURI: "u2", Title: "export.mp4", DurationMS: 25450, Width: 1280, Height: 720, SizeBytes: 12 * mb, CapturedAt: 0},
		}
		if g := FindSimilarVideos(transcoded, DefaultSimilarOptions()); len(g) != 0 {
			t.Fatalf("expected 0 groups under default AND, got %+v", g)
		}
		if g := FindSimilarVideos(transcoded, SimilarOptions{UseDuration: true, UseSize: true}); len(g) != 0 {
			t.Fatalf("expected 0 groups when UseSize=true and sizes differ, got %+v", g)
		}
		gDurOnly := FindSimilarVideos(transcoded, SimilarOptions{UseDuration: true})
		if len(gDurOnly) != 1 || gDurOnly[0].Confidence != MatchMedium {
			t.Fatalf("expected MatchMedium with UseDuration only, got %+v", gDurOnly)
		}
		if gDurOnly[0].Videos[0].ContentURI != "u1" {
			t.Fatalf("expected orig u1 kept first, got %s", gDurOnly[0].Videos[0].ContentURI)
		}
	})

	t.Run("no false positives on batch copied ModifiedAt or missing fields", func(t *testing.T) {
		videos := []store.Video{
			// Batch copied at exact same ModifiedAt, no CapturedAt, same size, different durations.
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 12340, SizeBytes: 10 * mb, ModifiedAt: 999999},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 18760, SizeBytes: 10 * mb, ModifiedAt: 999999},
			// Same duration and size, no CapturedAt -> must NOT match under default 3-way AND.
			{ID: "3", ContentURI: "u3", Title: "dl1.mp4", DurationMS: 15000, Width: 1920, Height: 1080, SizeBytes: 14 * mb, ModifiedAt: 999999, CapturedAt: 0},
			{ID: "4", ContentURI: "u4", Title: "dl2.mp4", DurationMS: 15000, Width: 1920, Height: 1080, SizeBytes: 14 * mb, ModifiedAt: 999999, CapturedAt: 0},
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
		// Under UseDuration only (15s clips -> tol 500ms):
		// A(15100)~B(15500), B(15500)~C(15900), C(15900)~D(16300),
		// but A->C is 800ms (> 500ms), so C and D must NOT chain into A's cluster.
		videos := []store.Video{
			{ID: "1", ContentURI: "u1", Title: "a.mp4", DurationMS: 15100, SizeBytes: 30 * mb, Width: 1920, Height: 1080},
			{ID: "2", ContentURI: "u2", Title: "b.mp4", DurationMS: 15500, SizeBytes: 20 * mb, Width: 1920, Height: 1080},
			{ID: "3", ContentURI: "u3", Title: "c.mp4", DurationMS: 15900, SizeBytes: 10 * mb, Width: 1920, Height: 1080},
			{ID: "4", ContentURI: "u4", Title: "d.mp4", DurationMS: 16300, SizeBytes: 5 * mb, Width: 1920, Height: 1080},
		}
		groups := FindSimilarVideos(videos, SimilarOptions{UseDuration: true})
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
