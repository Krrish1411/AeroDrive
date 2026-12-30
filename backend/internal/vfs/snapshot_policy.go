package vfs

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SnapshotEntry describes a remote VFS snapshot stored in #VFS-Index-Backups.
type SnapshotEntry struct {
	MsgID     int
	Drive     string // "normal" or "vault"
	FileName  string
	Caption   string
	CreatedAt time.Time
}

// RetentionPolicy defines GFS Time-Machine bucket counts.
type RetentionPolicy struct {
	KeepLatest  int // default 3
	KeepDaily   int // default 7
	KeepWeekly  int // default 4
	KeepMonthly int // default 0 (plug-in ready: set >0 for monthly tier)
	KeepYearly  int // default 0 (plug-in ready: set >0 for yearly tier)
}

// DefaultRetentionPolicy returns the standard 3 Latest + 7 Daily + 4 Weekly policy.
func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{KeepLatest: 3, KeepDaily: 7, KeepWeekly: 4}
}

// IsPinnedSnapshot reports whether a snapshot is explicitly pinned or a milestone that must never be pruned.
func IsPinnedSnapshot(e SnapshotEntry) bool {
	lowerName := strings.ToLower(strings.TrimSpace(e.FileName))
	if strings.HasPrefix(lowerName, "milestone_") || strings.HasPrefix(lowerName, "pinned_") {
		return true
	}
	upperCap := strings.ToUpper(e.Caption)
	return strings.Contains(upperCap, "[PINNED]") || strings.Contains(upperCap, "[MILESTONE]")
}

// SelectSnapshotsToDelete partitions entries into retained snapshots and Telegram message IDs safe to delete.
func SelectSnapshotsToDelete(entries []SnapshotEntry, policy RetentionPolicy) (keep []SnapshotEntry, deleteIDs []int) {
	if policy.KeepLatest <= 0 {
		policy.KeepLatest = 3
	}

	sorted := make([]SnapshotEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
		}
		return sorted[i].MsgID > sorted[j].MsgID
	})

	latestKept := 0
	dailyBuckets := make(map[string]bool)
	weeklyBuckets := make(map[string]bool)
	monthlyBuckets := make(map[string]bool)
	yearlyBuckets := make(map[string]bool)

	for _, e := range sorted {
		if IsPinnedSnapshot(e) {
			keep = append(keep, e)
			continue
		}
		if latestKept < policy.KeepLatest {
			latestKept++
			keep = append(keep, e)
			continue
		}

		ts := e.CreatedAt.UTC()
		dayKey := ts.Format("2006-01-02")
		if policy.KeepDaily > 0 && !dailyBuckets[dayKey] && len(dailyBuckets) < policy.KeepDaily {
			dailyBuckets[dayKey] = true
			keep = append(keep, e)
			continue
		}

		yr, wk := ts.ISOWeek()
		weekKey := fmt.Sprintf("%04d-W%02d", yr, wk)
		if policy.KeepWeekly > 0 && !weeklyBuckets[weekKey] && len(weeklyBuckets) < policy.KeepWeekly {
			weeklyBuckets[weekKey] = true
			keep = append(keep, e)
			continue
		}

		monthKey := ts.Format("2006-01")
		if policy.KeepMonthly > 0 && !monthlyBuckets[monthKey] && len(monthlyBuckets) < policy.KeepMonthly {
			monthlyBuckets[monthKey] = true
			keep = append(keep, e)
			continue
		}

		yearKey := ts.Format("2006")
		if policy.KeepYearly > 0 && !yearlyBuckets[yearKey] && len(yearlyBuckets) < policy.KeepYearly {
			yearlyBuckets[yearKey] = true
			keep = append(keep, e)
			continue
		}

		deleteIDs = append(deleteIDs, e.MsgID)
	}
	return keep, deleteIDs
}
