package main

import (
	"Quote/config"
	"Quote/db"
	"Quote/logger"
	"Quote/rest"
	"Quote/rest/api"
	"Quote/rest/internalApi"
	"Quote/utils/pathUtils"
	"Quote/utils/retryUtils"
	"Quote/utils/timeUtils"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/user"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/debug"
	"golang.org/x/sys/windows/svc/eventlog"
)

const (
	serviceName = "luxe_service"

	// eventSource is the name the service writes to the Windows Event Log under
	eventSource = "luxe_service"

	// startWaitHint is how long the Service Control Manager is told it can wait for the service to start
	startWaitHint = 30 * time.Second

	// stopWaitLimit is how long a stop request waits for the connection to the database, which may be in progress, to notice it
	stopWaitLimit = 10 * time.Second
)

// databasePolicy says how the service waits for the database. The database is on the internet, which a laptop is often not
// connected to yet when the service starts at boot, so there is no limit: the service keeps trying until the database
// answers, or until it is told to stop.
var databasePolicy = retryUtils.Policy{
	Limit:      0,
	FirstDelay: 2 * time.Second,
	MaxDelay:   30 * time.Second,
}

type LuxeService struct {
	name    string
	cfg     *config.RentalConfig
	logFile *os.File
	logger  *zap.SugaredLogger

	serversLock    sync.Mutex // Guards the web servers, which are started in the background
	webServer      *rest.Server
	internalServer *rest.Server
}

// prepare reads the config and opens the log. It needs nothing from the network, so it is quick.
func (m *LuxeService) prepare() error {
	cfg, err := config.InitConfigFromEnvYaml()
	if err != nil {
		// The config could not be read, for example because config.local.yml is not in the root path.
		// Open the log file first, so that the reason is not lost: nothing can be shown on a console when this is a service.
		rootPath := ""
		if cfg != nil {
			rootPath = cfg.RootPath // The config from the environment is there, only the config file failed
		}
		if f, openErr := logger.OpenLogFile(rootPath, "debug.log"); openErr == nil {
			m.logFile = f
			log.SetOutput(f)
		}
		return fmt.Errorf("failed to create config : %w", err)
	}
	m.cfg = cfg

	if err := pathUtils.Init(&cfg.RootPath); err != nil {
		return fmt.Errorf("failed to initialise the root path: %w", err)
	}

	// The log file goes in the root path. When it cannot be opened there (the folder does not exist, or the account that the
	// service runs as may not write in it, as is common in C:\Program Files) another folder is used instead.
	f, err := logger.OpenLogFile(cfg.RootPath, "debug.log")
	if err != nil {
		return fmt.Errorf("error opening the log file : %w", err)
	}
	m.logFile = f
	log.SetOutput(f)

	usedFallbackFolder := logger.FollowLogFile(cfg, f) // The logger follows the log file to the folder that works

	loger, err := logger.Init(cfg)
	if err != nil {
		return fmt.Errorf("failed to create logger : %w", err)
	}
	m.logger = loger

	// Where the service runs and as whom, since that decides what it may write and where it finds its files
	executable, workingDirectory, userName := "unknown", "unknown", "unknown"
	if value, err := os.Executable(); err == nil {
		executable = value
	}
	if value, err := os.Getwd(); err == nil {
		workingDirectory = value
	}
	if value, err := user.Current(); err == nil {
		userName = value.Username
	}
	loger.Infow("Service initialising", "rootPath", cfg.RootPath, "logFile", f.Name(), "executable", executable, "workingDirectory", workingDirectory, "user", userName)
	if usedFallbackFolder {
		loger.Warnf("The log file could not be opened in the root path %s, so %s is used instead", cfg.RootPath, f.Name())
	}

	if _, err := timeUtils.LoadLocation("Europe/Malta"); err != nil {
		return fmt.Errorf("failed to load the time zone : %w", err)
	}

	return nil
}

// connectAndServe waits for the database and then starts the web servers. It is run in the background, after the service
// has reported that it is running: the database is on the internet, and at boot the computer may not be connected yet, which
// can take any time. It returns when the web servers are started, or with the context's error when the service is told to stop.
func (m *LuxeService) connectAndServe(ctx context.Context) error {
	loger, cfg := m.logger, m.cfg

	loger.Infof("Waiting for the database %s on %s", cfg.PostgresDatabase, cfg.PostgresHost)
	err := retryUtils.Until(ctx, databasePolicy, db.InitRepo, func(attempt int, err error, wait time.Duration) {
		// The first attempts are all logged, then one in ten, so that a long wait does not fill the log
		if attempt <= 5 || attempt%10 == 0 {
			loger.Warnf("The database %s is not available yet (attempt %d): %s. Trying again in %s", cfg.PostgresDatabase, attempt, err.Error(), wait)
		}
	})
	if err != nil {
		return fmt.Errorf("failed to connect to database %s : %w", cfg.PostgresDatabase, err)
	}

	m.serversLock.Lock()
	defer m.serversLock.Unlock()

	// Web server
	webRouter := api.NewPublicAPIRouter()
	m.webServer = new(rest.Server)
	go func(server *rest.Server) {
		if err := server.Run(webRouter, cfg.ServerAddress); err != nil && err != http.ErrServerClosed {
			loger.Infof("error occured while running web server : %s", err.Error())
		}
	}(m.webServer)

	// Internal Server
	internalRouter := internalApi.NewInternalAPIRouter()
	m.internalServer = new(rest.Server)
	go func(server *rest.Server) {
		if err := server.Run(internalRouter, cfg.InternalServerAddress); err != nil &&
			err != http.ErrServerClosed {
			loger.Infof("error occured while running internal server : %s", err.Error())
		}
	}(m.internalServer)

	loger.Infof("Service ready: the web servers are listening on %s and %s", cfg.ServerAddress, cfg.InternalServerAddress)

	return nil
}

// terminate shuts the web servers down, if they were started, and closes the log.
func (m *LuxeService) terminate() {
	m.serversLock.Lock()
	webServer, internalServer := m.webServer, m.internalServer
	m.serversLock.Unlock()

	if m.cfg != nil && (webServer != nil || internalServer != nil) {
		// A context of its own: the one the service started with is long gone
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(m.cfg.ContextTimeout)*time.Second)
		defer cancel()

		if webServer != nil {
			webServer.Shutdown(ctx)
		}
		if internalServer != nil {
			internalServer.Shutdown(ctx)
		}
	}

	log.Println("Service shut down")

	if m.logger != nil {
		m.logger.Sync()
	}
	if m.logFile != nil {
		m.logFile.Close()
	}
}

func (m *LuxeService) Execute(args []string, r <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {

	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown

	// Answer the Service Control Manager at once
	status <- svc.Status{State: svc.StartPending, WaitHint: uint32(startWaitHint / time.Millisecond)}

	if err := m.prepare(); err != nil {
		// The service cannot run. It stops with a service specific exit code, which makes it a failure for the Service Control
		// Manager: that is what the recovery actions of the service react to.
		reportFailure("The service could not start : %s", err.Error())
		m.terminate()
		return true, 1
	}

	status <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	log.Print("Service started")

	// Connect to the database and start the web servers in the background: this can take a long time at boot
	runContext, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := m.connectAndServe(runContext); err != nil && runContext.Err() == nil {
			reportFailure("The web servers could not be started : %s", err.Error())
		}
	}()

loop:
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			log.Print("Shutting service...!")
			status <- svc.Status{State: svc.StopPending}

			cancelRun()
			select {
			case <-done: // The background start has noticed
			case <-time.After(stopWaitLimit): // It is in the middle of something that cannot be cancelled, such as a connection attempt
			}

			m.terminate()
			break loop
		default:
			log.Printf("Unexpected service control request #%d", c)
		}
	}

	return false, 0
}

// reportFailure records why the service cannot run.
//
// A service has no console, so a message that is only printed is lost. It goes to the log file (once that is open: until
// then the standard logger prints to the console) and to the Windows Event Log, where it can be read in the Event Viewer,
// under Windows Logs > Application.
func reportFailure(format string, args ...any) {
	message := fmt.Sprintf(format, args...)

	log.Print(message)
	if events, err := eventlog.Open(eventSource); err == nil {
		events.Error(1, message)
		events.Close()
	}
}

// fatal records why the service cannot run and stops the process.
func fatal(format string, args ...any) {
	reportFailure(format, args...)
	os.Exit(1)
}

func main() {
	service := &LuxeService{name: serviceName}

	// Started by the Service Control Manager it runs as a service. Started from a console (or a debugger) it runs in
	// debug mode instead, where Ctrl+C stops it.
	isWindowsService, err := svc.IsWindowsService()
	if err != nil {
		fatal("failed to find out whether it runs as a service : %s", err.Error())
	}

	if isWindowsService {
		if err := svc.Run(service.name, service); err != nil {
			fatal("Error running service in Service Control mode : %s", err.Error())
		}
	} else {
		if err := debug.Run(service.name, service); err != nil {
			fatal("Error running service in debug mode : %s", err.Error())
		}
	}
}
