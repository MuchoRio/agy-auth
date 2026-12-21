package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fikrilal/agy-auth/internal/agy"
	"github.com/fikrilal/agy-auth/internal/usage"
)

const usageFetchTimeout = 30 * time.Second
const usageWorkers = 4

type usageRowResult struct {
	snapshot usage.Snapshot
	detail   *usage.Detail
	groups   *usage.Groups
	err      error
}

type usageFetcher func(ctx context.Context, key string, token *agy.TokenFile) usageRowResult

func (a *App) enrichUsage(rows []accountRow) map[string]int {
	return a.enrichUsageContext(context.Background(), rows)
}

func (a *App) enrichUsageContext(parent context.Context, rows []accountRow) map[string]int {
	if a.Usage == nil {
		return nil
	}
	return a.enrichRowsContext(parent, rows, func(ctx context.Context, key string, token *agy.TokenFile) usageRowResult {
		snapshot, err := a.Usage.Fetch(ctx, key, token)
		return usageRowResult{snapshot: snapshot, err: err}
	})
}

func (a *App) enrichUsageFull(rows []accountRow) map[string]int {
	return a.enrichUsageFullContext(context.Background(), rows)
}

func (a *App) enrichUsageFullContext(parent context.Context, rows []accountRow) map[string]int {
	if a.UsageFull == nil {
		return a.enrichUsageContext(parent, rows)
	}
	return a.enrichRowsContext(parent, rows, func(ctx context.Context, key string, token *agy.TokenFile) usageRowResult {
		full, err := a.UsageFull.FetchFull(ctx, key, token)
		rowErr := err
		if rowErr == nil {
			rowErr = full.Err
		}
		result := usageRowResult{snapshot: full.Snapshot, err: rowErr}
		if full.Detail.Buckets != nil {
			detail := full.Detail
			result.detail = &detail
		}
		if full.Groups.Groups != nil {
			groups := full.Groups
			result.groups = &groups
		}
		return result
	})
}

func (a *App) enrichRowsContext(parent context.Context, rows []accountRow, fetch usageFetcher) map[string]int {
	if fetch == nil || len(rows) == 0 {
		return nil
	}
	if parent == nil {
		parent = context.Background()
	}
	type job struct {
		index int
		key   string
		token *agy.TokenFile
	}
	jobs := make([]job, 0, len(rows))
	for i := range rows {
		if rows[i].token == nil {
			continue
		}
		jobs = append(jobs, job{index: i, key: usageKey(rows[i]), token: rows[i].token})
	}
	if len(jobs) == 0 {
		return nil
	}

	stop := a.startSpinner("Fetching quota...")
	defer stop()

	ctx, cancel := context.WithTimeout(parent, usageFetchTimeout)
	defer cancel()
	queue := make(chan job)
	var wait sync.WaitGroup
	var mu sync.Mutex
	failures := map[string]int{}
	workers := usageWorkers
	if len(jobs) < workers {
		workers = len(jobs)
	}
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for job := range queue {
				if ctx.Err() != nil {
					return
				}
				result := fetch(ctx, job.key, job.token)
				if result.snapshot.Plan != "" {
					rows[job.index].Plan = result.snapshot.Plan
				}
				if result.snapshot.FiveHour != nil || result.snapshot.Weekly != nil {
					value := result.snapshot
					rows[job.index].Usage = &value
				}
				if result.detail != nil {
					rows[job.index].detail = result.detail
				}
				if result.groups != nil {
					rows[job.index].groups = result.groups
				}
				if result.err != nil {
					code := usage.ShortError(result.err)
					rows[job.index].UsageError = code
					mu.Lock()
					failures[code]++
					mu.Unlock()
					continue
				}
				rows[job.index].UsageError = ""
			}
		}()
	}
enqueue:
	for _, job := range jobs {
		select {
		case queue <- job:
		case <-ctx.Done():
			break enqueue
		}
	}
	close(queue)
	wait.Wait()
	return failures
}

func usageKey(row accountRow) string {
	if row.ID != "" {
		return row.ID
	}
	if row.token != nil {
		return "fp:" + row.token.Fingerprint()
	}
	return ""
}

func (a *App) warnUsageFailures(failures map[string]int) {
	if len(failures) == 0 {
		return
	}
	codes := make([]string, 0, len(failures))
	total := 0
	for code, count := range failures {
		codes = append(codes, code)
		total += count
	}
	sort.Strings(codes)
	parts := make([]string, 0, len(codes))
	for _, code := range codes {
		parts = append(parts, fmt.Sprintf("%s (%d)", code, failures[code]))
	}
	a.warn("quota lookup failed for %d account(s): %s", total, strings.Join(parts, ", "))
}

func autoSwitchCandidate(rows []accountRow) *accountRow {
	var active *accountRow
	for i := range rows {
		if rows[i].Active {
			active = &rows[i]
			break
		}
	}
	if active == nil || active.ID == "" || !quotaDataFresh(active) || !quotaExhausted(active) {
		return nil
	}

	return selectRotateCandidate(rows, active.ID)
}

func groupDataUsable(row *accountRow) bool {
	if row == nil || row.groups == nil || row.groups.Stale {
		return false
	}
	for _, group := range row.groups.Groups {
		if len(group.Buckets) > 0 {
			return true
		}
	}
	return false
}

func quotaDataFresh(row *accountRow) bool {
	if row == nil {
		return false
	}
	return groupDataUsable(row) ||
		(row.Usage != nil && !row.Usage.Stale) ||
		(row.detail != nil && !row.detail.Stale)
}

func quotaExhausted(row *accountRow) bool {
	if row == nil {
		return false
	}
	if groupDataUsable(row) {
		for _, group := range row.groups.Groups {
			for _, bucket := range group.Buckets {
				if bucket.RemainingPercent <= 0 {
					return true
				}
			}
		}
		return false
	}
	if row.Usage != nil && !row.Usage.Stale {
		if row.Usage.FiveHour != nil && row.Usage.FiveHour.RemainingPercent <= 0 {
			return true
		}
		if row.Usage.Weekly != nil && row.Usage.Weekly.RemainingPercent <= 0 {
			return true
		}
	}
	return row.detail != nil && !row.detail.Stale && row.detail.Exhausted()
}

func quotaAvailable(row *accountRow) bool {
	if row == nil {
		return false
	}
	if groupDataUsable(row) {
		hasData := false
		for _, group := range row.groups.Groups {
			for _, bucket := range group.Buckets {
				hasData = true
				if bucket.RemainingPercent <= 0 {
					return false
				}
			}
		}
		return hasData
	}
	hasData := false
	if row.Usage != nil && !row.Usage.Stale {
		hasData = true
		if row.Usage.FiveHour != nil && row.Usage.FiveHour.RemainingPercent <= 0 {
			return false
		}
		if row.Usage.Weekly != nil && row.Usage.Weekly.RemainingPercent <= 0 {
			return false
		}
	}
	if row.detail != nil && !row.detail.Stale {
		hasData = true
		if row.detail.Exhausted() {
			return false
		}
	}
	return hasData
}

func quotaNextReset(row *accountRow) time.Time {
	if row == nil {
		return time.Time{}
	}
	var next time.Time
	if groupDataUsable(row) {
		for _, group := range row.groups.Groups {
			for _, bucket := range group.Buckets {
				reset, ok := bucket.ResetAt()
				if !ok {
					continue
				}
				if next.IsZero() || reset.Before(next) {
					next = reset
				}
			}
		}
		if !next.IsZero() {
			return next
		}
	}
	if row.Usage != nil && !row.Usage.Stale {
		for _, window := range []*usage.Window{row.Usage.FiveHour, row.Usage.Weekly} {
			if window == nil || window.ResetsAt == nil {
				continue
			}
			if next.IsZero() || window.ResetsAt.Before(next) {
				next = *window.ResetsAt
			}
		}
	}
	if row.detail != nil && !row.detail.Stale {
		if lowest := row.detail.Lowest(); lowest != nil && lowest.ResetsAt != nil {
			if next.IsZero() || lowest.ResetsAt.Before(next) {
				next = *lowest.ResetsAt
			}
		}
	}
	return next
}
