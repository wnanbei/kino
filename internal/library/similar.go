package library

import (
	"sort"

	"github.com/wnanbei/kino/internal/store"
)

// SimilarOptions controls which metadata dimensions are enabled when detecting similar videos.
type SimilarOptions struct {
	UseCapturedAt bool
	UseDuration   bool
	UseSize       bool
	UseResolution bool
}

// DefaultSimilarOptions enables all four similarity dimensions: capture time, duration, size, and resolution.
func DefaultSimilarOptions() SimilarOptions {
	return SimilarOptions{
		UseCapturedAt: true,
		UseDuration:   true,
		UseSize:       true,
		UseResolution: true,
	}
}

// ActiveCount returns the number of enabled similarity criteria.
func (o SimilarOptions) ActiveCount() int {
	n := 0
	if o.UseCapturedAt {
		n++
	}
	if o.UseDuration {
		n++
	}
	if o.UseSize {
		n++
	}
	if o.UseResolution {
		n++
	}
	return n
}

// MatchConfidence indicates how strongly a group of videos is suspected to be duplicates.
type MatchConfidence int

const (
	MatchNone MatchConfidence = iota
	MatchMedium
	MatchHigh
)

// SimilarGroup represents a cluster of videos suspected to be duplicates or compressed variants.
// Videos[0] is the recommended copy to keep (highest resolution, largest size, earliest modified).
type SimilarGroup struct {
	ID         string
	Confidence MatchConfidence
	Reason     string
	Videos     []store.Video
}

// ReclaimableBytes returns the total size of all non-recommended copies in the group.
func (g SimilarGroup) ReclaimableBytes() int64 {
	if len(g.Videos) <= 1 {
		return 0
	}
	var sum int64
	for _, v := range g.Videos[1:] {
		if v.SizeBytes > 0 {
			sum += v.SizeBytes
		}
	}
	return sum
}

type pairEval struct {
	confidence MatchConfidence
	score      int
	durDiff    int64
	sizeDiff   int64
	reason     string
}

// FindSimilarVideos groups videos that appear to be duplicates or transcoded/compressed copies
// according to opts. Uses anchor-checked clustering to prevent chain drift.
func FindSimilarVideos(videos []store.Video, opts SimilarOptions) []SimilarGroup {
	if len(videos) < 2 || opts.ActiveCount() == 0 {
		return nil
	}

	type scoredPair struct {
		i, j int
		eval pairEval
	}
	var pairs []scoredPair
	for i := 0; i < len(videos); i++ {
		for j := i + 1; j < len(videos); j++ {
			if videos[i].ContentURI == videos[j].ContentURI {
				continue
			}
			ev := evaluateSimilarPair(videos[i], videos[j], opts)
			if ev.confidence != MatchNone {
				pairs = append(pairs, scoredPair{i: i, j: j, eval: ev})
			}
		}
	}
	if len(pairs) == 0 {
		return nil
	}

	sort.Slice(pairs, func(a, b int) bool {
		pa, pb := pairs[a], pairs[b]
		if pa.eval.confidence != pb.eval.confidence {
			return pa.eval.confidence > pb.eval.confidence
		}
		if pa.eval.score != pb.eval.score {
			return pa.eval.score > pb.eval.score
		}
		if pa.eval.durDiff != pb.eval.durDiff {
			return pa.eval.durDiff < pb.eval.durDiff
		}
		if pa.eval.sizeDiff != pb.eval.sizeDiff {
			return pa.eval.sizeDiff < pb.eval.sizeDiff
		}
		ua, ub := videos[pa.i].ContentURI, videos[pb.i].ContentURI
		if ua != ub {
			return ua < ub
		}
		return videos[pa.j].ContentURI < videos[pb.j].ContentURI
	})

	type cluster struct {
		members []int
		anchor  int
		conf    MatchConfidence
		score   int
		reason  string
	}
	clusters := make([]*cluster, 0)
	owner := make([]*cluster, len(videos))

	pickAnchor := func(members []int) int {
		best := members[0]
		for _, idx := range members[1:] {
			if compareKeepPriority(videos[idx], videos[best]) < 0 {
				best = idx
			}
		}
		return best
	}

	for _, p := range pairs {
		ci := owner[p.i]
		cj := owner[p.j]
		switch {
		case ci == nil && cj == nil:
			members := []int{p.i, p.j}
			c := &cluster{
				members: members,
				anchor:  pickAnchor(members),
				conf:    p.eval.confidence,
				score:   p.eval.score,
				reason:  p.eval.reason,
			}
			clusters = append(clusters, c)
			owner[p.i] = c
			owner[p.j] = c

		case ci != nil && cj == nil:
			if evaluateSimilarPair(videos[ci.anchor], videos[p.j], opts).confidence != MatchNone {
				ci.members = append(ci.members, p.j)
				ci.anchor = pickAnchor(ci.members)
				owner[p.j] = ci
			}

		case ci == nil && cj != nil:
			if evaluateSimilarPair(videos[cj.anchor], videos[p.i], opts).confidence != MatchNone {
				cj.members = append(cj.members, p.i)
				cj.anchor = pickAnchor(cj.members)
				owner[p.i] = cj
			}

		case ci != cj:
			if evaluateSimilarPair(videos[ci.anchor], videos[cj.anchor], opts).confidence != MatchNone {
				// Merge smaller/newer cluster into ci.
				for _, m := range cj.members {
					ci.members = append(ci.members, m)
					owner[m] = ci
				}
				ci.anchor = pickAnchor(ci.members)
				if cj.conf > ci.conf || (cj.conf == ci.conf && cj.score > ci.score) {
					ci.conf = cj.conf
					ci.score = cj.score
					ci.reason = cj.reason
				}
				cj.members = nil
			}
		}
	}

	groups := make([]SimilarGroup, 0, len(clusters))
	for _, c := range clusters {
		if len(c.members) < 2 {
			continue
		}
		vids := make([]store.Video, len(c.members))
		for k, idx := range c.members {
			vids[k] = videos[idx]
		}
		sort.Slice(vids, func(a, b int) bool {
			return compareKeepPriority(vids[a], vids[b]) < 0
		})
		groups = append(groups, SimilarGroup{
			ID:         stableID("simgroup", vids[0].ContentURI),
			Confidence: c.conf,
			Reason:     c.reason,
			Videos:     vids,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Confidence != groups[j].Confidence {
			return groups[i].Confidence > groups[j].Confidence
		}
		ri, rj := groups[i].ReclaimableBytes(), groups[j].ReclaimableBytes()
		if ri != rj {
			return ri > rj
		}
		if len(groups[i].Videos) != len(groups[j].Videos) {
			return len(groups[i].Videos) > len(groups[j].Videos)
		}
		if groups[i].Videos[0].Title != groups[j].Videos[0].Title {
			return groups[i].Videos[0].Title < groups[j].Videos[0].Title
		}
		return groups[i].Videos[0].ContentURI < groups[j].Videos[0].ContentURI
	})
	return groups
}

func evaluateSimilarPair(a, b store.Video, opts SimilarOptions) pairEval {
	active := opts.ActiveCount()
	if active == 0 {
		return pairEval{}
	}

	bothCap := a.CapturedAt > 0 && b.CapturedAt > 0
	bothDur := a.DurationMS > 0 && b.DurationMS > 0
	bothSize := a.SizeBytes > 0 && b.SizeBytes > 0
	bothRes := a.Width > 0 && a.Height > 0 && b.Width > 0 && b.Height > 0

	capDiff := absInt64(a.CapturedAt - b.CapturedAt)
	durDiff := absInt64(a.DurationMS - b.DurationMS)
	sizeDiff := absInt64(a.SizeBytes - b.SizeBytes)

	minDur := min(a.DurationMS, b.DurationMS)
	minSize := min(a.SizeBytes, b.SizeBytes)

	// Capture time predicate (strictly genuine CapturedAt > 0; never fall back to ModifiedAt).
	capExact := bothCap && capDiff <= 5_000
	capStartEnd := bothCap && bothDur && minDur > 5_000 && absInt64(capDiff-minDur) <= 5_000
	capMatch := capExact || capStartEnd

	// Duration predicate: <= 500ms for <10s clips, 1% clamped to [500ms, 2000ms] for longer clips.
	durExact := bothDur && durDiff <= 500
	durTol := int64(500)
	if minDur >= 10_000 {
		durTol = clampInt64(minDur/100, 500, 2000)
	}
	durMatch := bothDur && durDiff <= durTol

	// Size predicate: within 5% (minimum 64 KB).
	sizeExact := bothSize && sizeDiff == 0
	sizeMatch := bothSize && sizeDiff <= max(64*1024, minSize*5/100)

	// Resolution predicate: exact or swapped (rotation-tolerant) width/height match.
	resMatch := bothRes && ((a.Width == b.Width && a.Height == b.Height) || (a.Width == b.Height && a.Height == b.Width))

	// Strict conjunction across all enabled criteria.
	if opts.UseCapturedAt && !capMatch {
		return pairEval{}
	}
	if opts.UseDuration && !durMatch {
		return pairEval{}
	}
	if opts.UseSize && !sizeMatch {
		return pairEval{}
	}
	if opts.UseResolution && !resMatch {
		return pairEval{}
	}

	if active == 1 {
		switch {
		case opts.UseCapturedAt:
			return pairEval{MatchMedium, 60, durDiff, sizeDiff, "拍摄时间相近"}
		case opts.UseDuration:
			return pairEval{MatchMedium, 60, durDiff, sizeDiff, "视频时长相近"}
		case opts.UseSize:
			if sizeExact {
				return pairEval{MatchHigh, 80, durDiff, sizeDiff, "文件大小完全一致"}
			}
			return pairEval{MatchMedium, 60, durDiff, sizeDiff, "文件大小相近"}
		case opts.UseResolution:
			return pairEval{MatchMedium, 60, durDiff, sizeDiff, "视频分辨率一致"}
		}
		return pairEval{}
	}

	var parts []string
	allExact := true
	exactBonus := 0
	if opts.UseCapturedAt {
		parts = append(parts, "拍摄时间")
		if capExact {
			exactBonus += 2
		} else {
			allExact = false
		}
	}
	if opts.UseDuration {
		parts = append(parts, "时长")
		if durExact {
			exactBonus += 2
		} else {
			allExact = false
		}
	}
	if opts.UseSize {
		parts = append(parts, "大小")
		if sizeExact {
			exactBonus += 2
		} else {
			allExact = false
		}
	}
	if opts.UseResolution {
		parts = append(parts, "分辨率")
		exactBonus++
	}

	score := min(100, 70+active*6+exactBonus)
	var suffix string
	switch {
	case allExact:
		suffix = "完全一致"
	case active >= 3:
		suffix = "均符合"
	default:
		suffix = "符合"
	}
	return pairEval{MatchHigh, score, durDiff, sizeDiff, joinCriteria(parts) + suffix}
}

func joinCriteria(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + "与" + parts[1]
	default:
		out := parts[0]
		for i := 1; i < len(parts)-1; i++ {
			out += "、" + parts[i]
		}
		return out + "与" + parts[len(parts)-1]
	}
}

// compareKeepPriority returns <0 if a should be kept over b.
// Priority: higher resolution -> larger file size -> has CapturedAt -> earlier ModifiedAt -> URI.
func compareKeepPriority(a, b store.Video) int {
	pxA := int64(a.Width) * int64(a.Height)
	pxB := int64(b.Width) * int64(b.Height)
	if pxA != pxB {
		if pxA > pxB {
			return -1
		}
		return 1
	}
	if a.SizeBytes != b.SizeBytes {
		if a.SizeBytes > b.SizeBytes {
			return -1
		}
		return 1
	}
	hasCapA := a.CapturedAt > 0
	hasCapB := b.CapturedAt > 0
	if hasCapA != hasCapB {
		if hasCapA {
			return -1
		}
		return 1
	}
	if a.ModifiedAt != b.ModifiedAt {
		if a.ModifiedAt < b.ModifiedAt {
			return -1
		}
		return 1
	}
	if a.ContentURI < b.ContentURI {
		return -1
	}
	if a.ContentURI > b.ContentURI {
		return 1
	}
	return 0
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
