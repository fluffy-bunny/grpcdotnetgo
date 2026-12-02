package backgroundtasks

import (
	"reflect"
	"time"

	contracts_backgroundtasks "github.com/fluffy-bunny/grpcdotnetgo/pkg/contracts/backgroundtasks"
	"github.com/fluffy-bunny/grpcdotnetgo/pkg/utils"
	di "github.com/fluffy-bunny/sarulabsdi"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// NewScheduledJob ...
func NewScheduledJob(job cron.Job, schedule string) *contracts_backgroundtasks.ScheduledJob {
	return &contracts_backgroundtasks.ScheduledJob{
		Job:      job,
		Schedule: schedule,
	}
}

// NewScheduledJobs ...
func NewScheduledJobs(jobs ...*contracts_backgroundtasks.ScheduledJob) contracts_backgroundtasks.ScheduledJobs {
	return jobs
}

// NewOneTimeJob ...
func NewOneTimeJob(job cron.Job, delay time.Duration) *contracts_backgroundtasks.OneTimeJob {
	return &contracts_backgroundtasks.OneTimeJob{
		Job:   job,
		Delay: delay,
	}
}

// NewOneTimeJobs ...
func NewOneTimeJobs(jobs ...*contracts_backgroundtasks.OneTimeJob) contracts_backgroundtasks.OneTimeJobs {
	return jobs
}

type serviceBackgroundTasks struct {
	JobsProviders []contracts_backgroundtasks.IJobsProvider `inject:"optional"`
	scheduler     *cron.Cron
}

func assertImplementation() {
	var _ contracts_backgroundtasks.IBackgroundTasks = (*serviceBackgroundTasks)(nil)
}

// AddSingletonBackgroundTasks ...
func AddSingletonBackgroundTasks(builder *di.Builder) {
	contracts_backgroundtasks.AddSingletonIBackgroundTasks(builder, reflect.TypeOf(&serviceBackgroundTasks{}))
}

func (s *serviceBackgroundTasks) Ctor() {
	if !utils.IsEmptyOrNil(s.JobsProviders) {
		log.Info().Msg("Starting BackgroundTasks")
		logger := cronLogger{logger: log.With().Str("component", "backgroundtasks").Logger()}
		s.scheduler = newScheduler(logger)
		for _, jp := range s.JobsProviders {
			scheduleJobs(s.scheduler, logger, jp)
		}
	}
}
func (s *serviceBackgroundTasks) Close() {
	if s.scheduler != nil {
		log.Info().Msg("Closing BackgroundTasks")
		// Stops new runs without waiting for running ones, as before.
		s.scheduler.Stop()
	}
}

// cronLogger adapts zerolog to cron.Logger, so the scheduler's own messages are JSON like the rest of
// the service's output. cron reports every schedule and run through Info, which goes to debug.
type cronLogger struct {
	logger zerolog.Logger
}

func (l cronLogger) Info(msg string, keysAndValues ...interface{}) {
	l.logger.Debug().Fields(keysAndValues).Msg(msg)
}

func (l cronLogger) Error(err error, msg string, keysAndValues ...interface{}) {
	l.logger.Error().Err(err).Fields(keysAndValues).Msg(msg)
}

// newScheduler returns a started scheduler that parses the standard 5-field cron syntax and its
// descriptors ("@every 1h30m", "@midnight"), as bamzi/jobrunner did. Every job runs with what jobrunner
// meant to give it: a panic is recovered and logged at error, with its stack, instead of crashing the
// service, and a run still going delays the next one rather than overlapping it.
func newScheduler(logger cron.Logger) *cron.Cron {
	scheduler := cron.New(
		cron.WithLogger(logger),
		cron.WithChain(cron.Recover(logger), cron.DelayIfStillRunning(logger)),
	)
	scheduler.Start()
	return scheduler
}

// scheduleJobs registers a provider's jobs: scheduled ones with the scheduler, one-time ones on a timer.
// A schedule that does not parse is logged instead of dropped silently.
func scheduleJobs(scheduler *cron.Cron, logger cron.Logger, provider contracts_backgroundtasks.IJobsProvider) {
	for _, sj := range provider.GetScheduledJobs() {
		if _, err := scheduler.AddJob(sj.Schedule, sj.Job); err != nil {
			logger.Error(err, "Background job not scheduled: invalid schedule", "schedule", sj.Schedule)
		}
	}
	for _, otj := range provider.GetOneTimeJobs() {
		time.AfterFunc(otj.Delay, cron.NewChain(cron.Recover(logger)).Then(otj.Job).Run)
	}
}
