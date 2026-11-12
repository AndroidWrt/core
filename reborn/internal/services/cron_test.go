// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"testing"
	"time"
)

func at(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04 Mon", s, time.Local)
	return t
}

func TestCronParseAndDue(t *testing.T) {
	jobs, errs := parseCrontab(`# comment
PATH=/system/bin
*/15 * * * * echo quarter
0 3 * * mon-fri  sh /data/androidwrt/etc/backup.sh  >/dev/null
30 4 1,15 * 0 echo dom-or-dow
0 0 * * 1-7 echo every-day
@daily echo midnight
@reboot echo boot
`)
	if len(errs) != 0 || len(jobs) != 6 {
		t.Fatalf("jobs %d errs %v", len(jobs), errs)
	}
	if jobs[1].Command != "sh /data/androidwrt/etc/backup.sh  >/dev/null" || jobs[1].Line != 4 {
		t.Errorf("command %q line %d", jobs[1].Command, jobs[1].Line)
	}
	cases := []struct {
		job  int
		when string
		want bool
	}{
		{0, "2026-10-23 10:45 Fri", true}, {0, "2026-10-23 10:44 Fri", false},
		{1, "2026-10-23 03:00 Fri", true}, {1, "2026-10-25 03:00 Sun", false},
		// Both day fields restricted: the 1st/15th OR any Sunday
		{2, "2026-10-15 04:30 Thu", true}, {2, "2026-10-25 04:30 Sun", true}, {2, "2026-10-23 04:30 Fri", false},
		{3, "2026-10-25 00:00 Sun", true}, {3, "2026-10-26 00:00 Mon", true},
		{4, "2026-10-23 00:00 Fri", true}, {4, "2026-10-23 00:01 Fri", false},
		{5, "2026-10-23 00:00 Fri", false},
	}
	for _, c := range cases {
		if got := jobs[c.job].due(at(c.when)); got != c.want {
			t.Errorf("job %d (%s) at %s = %v", c.job, jobs[c.job].Spec, c.when, got)
		}
	}
	if !jobs[5].Reboot {
		t.Error("@reboot not recognised")
	}
}

func TestCronErrors(t *testing.T) {
	_, errs := parseCrontab("61 * * * * x\n* * * * \n*/0 * * * * x\n5-1 * * * * x\n@sometimes x\n* * * foo * x\n")
	for _, line := range []int{1, 2, 3, 4, 5, 6} {
		if errs[line] == "" {
			t.Errorf("line %d accepted", line)
		}
	}
}
