package syncengine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSchedule represents a standard 5-field cron schedule: minute hour dom month dow.
type CronSchedule struct {
	min   [60]bool
	hour  [24]bool
	dom   [32]bool // 1..31
	month [13]bool // 1..12
	dow   [7]bool  // 0..6 (Sunday=0)
}

func ParseCron(expr string) (*CronSchedule, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, errors.New("Cron 表达式必须为 5 段（分 时 日 月 周），例如: */10 10-23 * * *")
	}
	s := &CronSchedule{}
	if err := parseCronField(fields[0], 0, 59, s.min[:]); err != nil {
		return nil, fmt.Errorf("分钟段错误: %w", err)
	}
	if err := parseCronField(fields[1], 0, 23, s.hour[:]); err != nil {
		return nil, fmt.Errorf("小时段错误: %w", err)
	}
	if err := parseCronField(fields[2], 1, 31, s.dom[:]); err != nil {
		return nil, fmt.Errorf("日期段错误: %w", err)
	}
	if err := parseCronField(fields[3], 1, 12, s.month[:]); err != nil {
		return nil, fmt.Errorf("月份段错误: %w", err)
	}
	if err := parseCronField(fields[4], 0, 6, s.dow[:]); err != nil {
		return nil, fmt.Errorf("星期段错误: %w", err)
	}
	return s, nil
}

func parseCronField(field string, minVal, maxVal int, bits []bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return errors.New("空片段")
		}
		step := 1
		rangePart := part
		if idx := strings.Index(part, "/"); idx >= 0 {
			rangePart = part[:idx]
			st, err := strconv.Atoi(part[idx+1:])
			if err != nil || st <= 0 {
				return fmt.Errorf("无效步长: %s", part)
			}
			step = st
		}

		start, end := minVal, maxVal
		if rangePart != "*" && rangePart != "" {
			if idx := strings.Index(rangePart, "-"); idx >= 0 {
				a, err1 := strconv.Atoi(rangePart[:idx])
				b, err2 := strconv.Atoi(rangePart[idx+1:])
				if err1 != nil || err2 != nil || a < minVal || b > maxVal || a > b {
					return fmt.Errorf("无效范围: %s", part)
				}
				start, end = a, b
			} else {
				v, err := strconv.Atoi(rangePart)
				if err != nil {
					return fmt.Errorf("无效数值: %s", part)
				}
				// Allow 7 as Sunday in dow
				if maxVal == 6 && v == 7 {
					v = 0
				}
				if v < minVal || v > maxVal {
					return fmt.Errorf("数值越界: %s", part)
				}
				start = v
				if !strings.Contains(part, "/") {
					end = v
				}
			}
		}

		for v := start; v <= end; v += step {
			bits[v] = true
		}
	}
	return nil
}

func (s *CronSchedule) Match(t time.Time) bool {
	return s.min[t.Minute()] &&
		s.hour[t.Hour()] &&
		s.dom[t.Day()] &&
		s.month[int(t.Month())] &&
		s.dow[int(t.Weekday())]
}

// NextRuns computes the next n matching timestamps strictly after `from`.
func (s *CronSchedule) NextRuns(from time.Time, n int) []time.Time {
	if n <= 0 {
		return nil
	}
	cur := from.Truncate(time.Minute).Add(time.Minute)
	limit := cur.Add(366 * 24 * time.Hour)
	out := make([]time.Time, 0, n)

	for len(out) < n && cur.Before(limit) {
		if !s.month[int(cur.Month())] {
			cur = time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, cur.Location())
			continue
		}
		if !s.dom[cur.Day()] || !s.dow[int(cur.Weekday())] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, cur.Location())
			continue
		}
		if !s.hour[cur.Hour()] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, cur.Location())
			continue
		}
		if !s.min[cur.Minute()] {
			cur = cur.Add(time.Minute)
			continue
		}
		out = append(out, cur)
		cur = cur.Add(time.Minute)
	}
	return out
}
