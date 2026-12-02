package backgroundtasks

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	contracts_backgroundtasks "github.com/fluffy-bunny/grpcdotnetgo/pkg/contracts/backgroundtasks"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog"
)

// syncBuffer is a bytes.Buffer safe for the scheduler's goroutines to write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) lines(t *testing.T) []map[string]interface{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var record map[string]interface{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %s", line)
		}
		out = append(out, record)
	}
	return out
}

type jobs struct {
	scheduled contracts_backgroundtasks.ScheduledJobs
	oneTime   contracts_backgroundtasks.OneTimeJobs
}

func (j jobs) GetScheduledJobs() contracts_backgroundtasks.ScheduledJobs { return j.scheduled }
func (j jobs) GetOneTimeJobs() contracts_backgroundtasks.OneTimeJobs     { return j.oneTime }

func TestPanickingJobIsLoggedAsOneJSONErrorLine(t *testing.T) {
	buf := &syncBuffer{}
	logger := cronLogger{logger: zerolog.New(buf).Level(zerolog.InfoLevel)}
	scheduler := newScheduler(logger)
	defer scheduler.Stop()

	ran := make(chan struct{})
	scheduleJobs(scheduler, logger, jobs{oneTime: NewOneTimeJobs(NewOneTimeJob(cron.FuncJob(func() {
		defer close(ran)
		panic("boom")
	}), 0))})

	<-ran
	var lines []map[string]interface{}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if lines = buf.lines(t); len(lines) > 0 {
			break
		}
	}
	if len(lines) != 1 {
		t.Fatalf("want 1 log line, got %d: %v", len(lines), lines)
	}
	if line := lines[0]; line["level"] != "error" || line["message"] != "panic" || line["error"] != "boom" ||
		!strings.Contains(line["stack"].(string), "goroutine") {
		t.Fatalf("unexpected record: %v", line)
	}
}

func TestScheduleJobsLogsAnInvalidSchedule(t *testing.T) {
	buf := &syncBuffer{}
	logger := cronLogger{logger: zerolog.New(buf).Level(zerolog.InfoLevel)}
	scheduler := newScheduler(logger)
	defer scheduler.Stop()

	noop := cron.FuncJob(func() {})
	scheduleJobs(scheduler, logger, jobs{scheduled: NewScheduledJobs(
		NewScheduledJob(noop, "@every 1h"),
		NewScheduledJob(noop, "not a schedule"),
	)})

	if got := len(scheduler.Entries()); got != 1 {
		t.Fatalf("want the valid job scheduled, got %d entries", got)
	}
	lines := buf.lines(t)
	if len(lines) != 1 || lines[0]["level"] != "error" || lines[0]["schedule"] != "not a schedule" {
		t.Fatalf("unexpected log: %v", lines)
	}
}
