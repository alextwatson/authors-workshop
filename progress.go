package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const progressFile = "progress.json"

// progressLog is the content of progress.json — one row per calendar day the
// project was written in, keyed by local date (YYYY-MM-DD). Storing each day's
// starting and current manuscript word count answers "how much have I written
// today?" without keeping an event history, and at a few dozen bytes a day the
// file stays small enough to leave unpruned for the life of the project.
type progressLog struct {
	Version int               `json:"version"`
	Days    map[string]dayRow `json:"days"`
}

type dayRow struct {
	Start int `json:"start"`
	Total int `json:"total"`
}

// ProgressDay is today's row as the frontend sees it: Total-Start is the number
// of words written today, which it shows against the project's daily goal.
type ProgressDay struct {
	Date  string `json:"date"`
	Start int    `json:"start"`
	Total int    `json:"total"`
}

// readProgressLog returns the recorded history, or an empty log for a project
// that has never been synced (or whose file is unreadable — progress is a
// convenience, never a reason to fail a save).
func readProgressLog(projectPath string) progressLog {
	empty := progressLog{Version: 1, Days: map[string]dayRow{}}
	data, err := os.ReadFile(filepath.Join(projectPath, progressFile))
	if err != nil {
		return empty
	}
	var parsed progressLog
	if json.Unmarshal(data, &parsed) != nil || parsed.Days == nil {
		return empty
	}
	parsed.Version = 1
	return parsed
}

// SyncProgress records the manuscript's current word count against today and
// returns the day's row. The frontend passes the total in rather than having Go
// re-walk every chapter on each save — it already tracks per-document word
// counts for the chapter list, so the number is there for free.
func (a *App) SyncProgress(projectPath string, total int) (ProgressDay, error) {
	if total < 0 {
		total = 0
	}
	// Local date, not UTC: a writer's "today" is the one on their wall clock.
	today := time.Now().Format("2006-01-02")
	log := readProgressLog(projectPath)

	row, ok := log.Days[today]
	if !ok {
		// A new day starts where the last recorded one ended, so words written
		// while the app was closed land on the day they were saved. With no
		// history at all (a project's first sync) today simply starts at zero
		// words written.
		row.Start = total
		latest := ""
		for date := range log.Days {
			if date < today && date > latest {
				latest = date
			}
		}
		if latest != "" {
			row.Start = log.Days[latest].Total
		}
	}
	// Cutting text shouldn't leave the day stuck at a negative count.
	if total < row.Start {
		row.Start = total
	}
	row.Total = total
	log.Days[today] = row

	if err := writeJSON(filepath.Join(projectPath, progressFile), log); err != nil {
		return ProgressDay{}, err
	}
	return ProgressDay{Date: today, Start: row.Start, Total: row.Total}, nil
}
