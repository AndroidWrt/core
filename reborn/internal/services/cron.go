// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// System → Scheduled Tasks (mirrors LuCI's crontab editor for /etc/crontabs/root). Android has no crond, so rebornd
// schedules the jobs itself. The file is read again every minute: edits over SSH apply without a restart.
// Jobs run as root through /system/bin/sh, with their output in log/cron.log.

func CrontabPath() string { return filepath.Join(sys.EtcDir, "crontab") }
func cronLogPath() string { return filepath.Join(sys.LogDir, "cron.log") }

type cronField [64]bool // allowed values (minute 0-59, hour 0-23, day 1-31, month 1-12, weekday 0-6)

type CronJob struct {
	Line                     int
	Spec                     string
	Command                  string
	Reboot                   bool
	min, hour, dom, mon, dow cronField
	domStar, dowStar         bool
}

var cronNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

var cronAliases = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *", "@weekly": "0 0 * * 0",
	"@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

func cronNum(s string, lo, hi int) (int, error) {
	if v, ok := cronNames[strings.ToLower(s)]; ok {
		return v, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < lo || v > hi {
		return 0, fmt.Errorf("%q is not in %d-%d", s, lo, hi)
	}
	return v, nil
}

// parseCronField parses "*", "*/5", "1-5", "1,15,30", "mon-fri", "0-23/2"
func parseCronField(s string, lo, hi int) (f cronField, star bool, err error) {
	for _, part := range strings.Split(s, ",") {
		rng, stepStr, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			if step, err = strconv.Atoi(stepStr); err != nil || step < 1 {
				return f, false, fmt.Errorf("step %q", stepStr)
			}
		}
		a, b := lo, hi
		switch {
		case rng == "*":
			star = star || !hasStep
		case strings.Contains(rng, "-"):
			x, y, _ := strings.Cut(rng, "-")
			if a, err = cronNum(x, lo, hi); err != nil {
				return
			}
			if b, err = cronNum(y, lo, hi); err != nil {
				return
			}
			if a > b {
				return f, false, fmt.Errorf("range %q", rng)
			}
		default:
			if a, err = cronNum(rng, lo, hi); err != nil {
				return
			}
			b = a
			if hasStep {
				b = hi
			}
		}
		for v := a; v <= b; v += step {
			f[v] = true
		}
	}
	return f, star, nil
}

// parseCrontab returns the jobs and the problems (line number → message); comments, blank and VAR=value lines are skipped
func parseCrontab(text string) ([]CronJob, map[int]string) {
	var jobs []CronJob
	errs := map[int]string{}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, _, ok := strings.Cut(line, "="); ok && !strings.ContainsAny(k, " \t") {
			continue // environment assignment
		}
		f := strings.Fields(line)
		j := CronJob{Line: i + 1}
		if strings.HasPrefix(f[0], "@") {
			if len(f) < 2 {
				errs[i+1] = "missing command"
				continue
			}
			j.Command = strings.TrimSpace(strings.TrimPrefix(line, f[0]))
			if f[0] == "@reboot" {
				j.Reboot, j.Spec = true, f[0]
				jobs = append(jobs, j)
				continue
			}
			alias, ok := cronAliases[f[0]]
			if !ok {
				errs[i+1] = "unknown " + f[0]
				continue
			}
			j.Spec = f[0]
			f = append(strings.Fields(alias), "x")
		} else {
			if len(f) < 6 {
				errs[i+1] = "needs 5 time fields and a command"
				continue
			}
			j.Spec = strings.Join(f[:5], " ")
			cmd := line
			for k := 0; k < 5; k++ {
				cmd = strings.TrimSpace(cmd[len(strings.Fields(cmd)[0]):])
			}
			j.Command = cmd
		}
		var err error
		if j.min, _, err = parseCronField(f[0], 0, 59); err == nil {
			if j.hour, _, err = parseCronField(f[1], 0, 23); err == nil {
				if j.dom, j.domStar, err = parseCronField(f[2], 1, 31); err == nil {
					if j.mon, _, err = parseCronField(f[3], 1, 12); err == nil {
						j.dow, j.dowStar, err = parseCronField(f[4], 0, 7)
						j.dow[0] = j.dow[0] || j.dow[7] // 7 is Sunday too
					}
				}
			}
		}
		if err != nil {
			errs[i+1] = err.Error()
			continue
		}
		jobs = append(jobs, j)
	}
	return jobs, errs
}

// due reports whether the job runs in the minute of t. As in Vixie cron, when both day of month and day of week
// are restricted, either one matching is enough.
func (j *CronJob) due(t time.Time) bool {
	if j.Reboot || !j.min[t.Minute()] || !j.hour[t.Hour()] || !j.mon[int(t.Month())] {
		return false
	}
	domOK, dowOK := j.dom[t.Day()], j.dow[int(t.Weekday())]
	if !j.domStar && !j.dowStar {
		return domOK || dowOK
	}
	return domOK && dowOK
}

var cronLog sync.Mutex

func cronRun(j CronJob) {
	cmd := exec.Command("/system/bin/sh", "-c", j.Command)
	cmd.Dir = sys.Base
	cmd.Env = append(os.Environ(), "HOME="+sys.Base, "PATH="+sys.BinDir+":/system/bin:/system/xbin:/vendor/bin")
	start := time.Now()
	out, err := cmd.CombinedOutput()
	status := "ok"
	if err != nil {
		status = err.Error()
	}
	cronLog.Lock()
	defer cronLog.Unlock()
	lp := cronLogPath()
	if st, e := os.Stat(lp); e == nil && st.Size() > 256<<10 {
		os.Rename(lp, lp+".1")
	}
	f, e := os.OpenFile(lp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s [line %d] %s (%s, %s)\n", start.Format("2006-01-02 15:04:05"), j.Line, j.Command, status, time.Since(start).Round(time.Millisecond))
	if s := strings.TrimSpace(string(out)); s != "" {
		fmt.Fprintln(f, sys.Truncate(s, 8<<10))
	}
}

// CronLoop wakes at the start of every minute; @reboot jobs run once when rebornd starts
func CronLoop() {
	b, _ := os.ReadFile(CrontabPath())
	jobs, _ := parseCrontab(string(b))
	for _, j := range jobs {
		if j.Reboot {
			go cronRun(j)
		}
	}
	for {
		now := time.Now()
		time.Sleep(now.Truncate(time.Minute).Add(time.Minute).Sub(now))
		t := time.Now()
		b, err := os.ReadFile(CrontabPath())
		if err != nil {
			continue
		}
		jobs, errs := parseCrontab(string(b))
		if len(errs) > 0 && t.Minute() == 0 {
			log.Printf("cron: %s has %d invalid line(s)", CrontabPath(), len(errs))
		}
		for _, j := range jobs {
			if j.due(t) {
				go cronRun(j)
			}
		}
	}
}

func HCrontab(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		if _, errs := parseCrontab(in.Text); len(errs) > 0 {
			var msg []string
			for line, e := range errs {
				msg = append(msg, fmt.Sprintf("line %d: %s", line, e))
			}
			httpx.FailCode(w, 400, "bad_crontab", strings.Join(msg, "; "))
			return
		}
		text := strings.TrimRight(in.Text, "\n") + "\n"
		if strings.TrimSpace(in.Text) == "" {
			text = ""
		}
		if err := sys.WriteAtomic(CrontabPath(), []byte(text), 0600); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		httpx.Result(w, "saved_applied", nil)
		return
	}
	b, _ := os.ReadFile(CrontabPath())
	httpx.OK(w, map[string]string{"text": string(b)})
}
