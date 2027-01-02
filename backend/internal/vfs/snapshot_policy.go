package vfs

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SnapshotEntry describes a remote VFS snapshot stored in #Normal-VFS-Backups or #Vault-VFS-Backups.
type SnapshotEntry struct {
	MsgID     int
	Drive     string // "normal" or "vault"
	Tier      string // "daily", "weekly", or "manual"
	FileName  string
	Caption   string
	CreatedAt time.Time
}

// RetentionPolicy defines Time-Machine bucket counts.
type RetentionPolicy struct {
	KeepLatest  int // fallback safety count for legacy/unclassified entries
	KeepDaily   int // default 7 (1 newest per calendar day)
	KeepWeekly  int // default 4 (1 newest per ISO week)
	KeepManual  int // default 5 (newest 5 manual snapshots)
	KeepMonthly int // default 0 (plug-in ready)
	KeepYearly  int // default 0 (plug-in ready)
}

// DefaultRetentionPolicy returns the standard 7 Daily + 4 Weekly + 5 Manual policy.
func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{KeepLatest: 3, KeepDaily: 7, KeepWeekly: 4, KeepManual: 5}
}

// FormatSnapshotFilename builds a human-readable snapshot filename for a drive and tier.
func FormatSnapshotFilename(drive, tier string, ts time.Time) string {
	utc := ts.UTC()
	prefix, ext := "vfs", ".db.zst"
	if drive == "vault" {
		prefix, ext = "vault", ".vdb"
	}
	switch tier {
	case "weekly":
		yr, wk := utc.ISOWeek()
		return fmt.Sprintf("%s_weekly_%04d-W%02d%s", prefix, yr, wk, ext)
	case "manual":
		return fmt.Sprintf("%s_manual_%s%s", prefix, utc.Format("2006-01-02_15-04"), ext)
	default:
		return fmt.Sprintf("%s_daily_%s%s", prefix, utc.Format("2006-01-02_Mon"), ext)
	}
}

// ClassifySnapshotFilename detects drive ("normal"|"vault") and tier ("daily"|"weekly"|"manual").
// vault_header.json is explicitly ignored.
func ClassifySnapshotFilename(name string) (drive string, tier string, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "vault_header.json" {
		return "", "", false
	}
	switch {
	case strings.HasPrefix(lower, "vfs_daily_") && strings.HasSuffix(lower, ".db.zst"):
		return "normal", "daily", true
	case strings.HasPrefix(lower, "vfs_weekly_") && strings.HasSuffix(lower, ".db.zst"):
		return "normal", "weekly", true
	case strings.HasPrefix(lower, "vfs_manual_") && strings.HasSuffix(lower, ".db.zst"):
		return "normal", "manual", true
	case strings.HasPrefix(lower, "vault_daily_") && strings.HasSuffix(lower, ".vdb"):
		return "vault", "daily", true
	case strings.HasPrefix(lower, "vault_weekly_") && strings.HasSuffix(lower, ".vdb"):
		return "vault", "weekly", true
	case strings.HasPrefix(lower, "vault_manual_") && strings.HasSuffix(lower, ".vdb"):
		return "vault", "manual", true
	default:
		return "", "", false
	}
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
// Manual, daily, and weekly tiers are tracked independently so auto-syncs never prune manual backups.
func SelectSnapshotsToDelete(entries []SnapshotEntry, policy RetentionPolicy) (keep []SnapshotEntry, deleteIDs []int) {
	sorted := make([]SnapshotEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
		}
		return sorted[i].MsgID > sorted[j].MsgID
	})

	manualKept := 0
	dailyBuckets := make(map[string]bool)
	weeklyBuckets := make(map[string]bool)
	monthlyBuckets := make(map[string]bool)
	yearlyBuckets := make(map[string]bool)
	latestKept := 0

	for _, e := range sorted {
		if IsPinnedSnapshot(e) {
			keep = append(keep, e)
			continue
		}
		tier := e.Tier
		if tier == "" {
			if _, parsedTier, ok := ClassifySnapshotFilename(e.FileName); ok {
				tier = parsedTier
			}
		}
		ts := e.CreatedAt.UTC()
		switch tier {
		case "manual":
			limit := policy.KeepManual
			if limit < 0 {
				limit = 5
			}
			if manualKept < limit {
				manualKept++
				keep = append(keep, e)
			} else {
				deleteIDs = append(deleteIDs, e.MsgID)
			}
		case "daily":
			dayKey := ts.Format("2006-01-02")
			if policy.KeepDaily > 0 && !dailyBuckets[dayKey] && len(dailyBuckets) < policy.KeepDaily {
				dailyBuckets[dayKey] = true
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
		case "weekly":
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
		default:
			if policy.KeepLatest > 0 && latestKept < policy.KeepLatest {
				latestKept++
				keep = append(keep, e)
				continue
			}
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
	}
	if len(sorted) > 0 && len(keep) == 0 {
		newest := sorted[0]
		keep = append(keep, newest)
		filtered := deleteIDs[:0]
		for _, id := range deleteIDs {
			if id != newest.MsgID {
				filtered = append(filtered, id)
			}
		}
		deleteIDs = filtered
	}
	return keep, deleteIDs
}
