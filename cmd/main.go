package main

import (
	"Quote/config"
	"Quote/db"
	"Quote/logger"
	"Quote/rest"
	"Quote/rest/api"
	"Quote/rest/internalApi"
	"Quote/utils/pathUtils"
	"Quote/utils/timeUtils"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/user"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/debug"
	"golang.org/x/sys/windows/svc/eventlog"
)

type LuxeService struct {
	name           string
	cfg            *config.RentalConfig
	ctx            context.Context
	logger         *zap.SugaredLogger
	webServer      *rest.Server
	internalServer *rest.Server
}

func (m *LuxeService) terminate() {
	m.webServer.Shutdown(m.ctx)
	m.internalServer.Shutdown(m.ctx)
	log.Println("Service shut down")
}

func (m *LuxeService) Execute(args []string, r <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {

	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown

	status <- svc.Status{State: svc.StartPending}

	status <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

loop:
	for {
		for c := range r {
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				log.Print("Shutting service...!")
				m.terminate()
				break loop
			default:
				log.Printf("Unexpected service control request #%d", c)
			}
		}
	}

	status <- svc.Status{State: svc.StopPending}
	return false, 0
}

// eventSource is the name the service writes to the Windows Event Log under
const eventSource = "luxe_service"

// fatal records why the service cannot run and stops it.
//
// A service has no console, so a message that is only printed is lost. It goes to the log file (once that is open: until
// then the standard logger prints to the console) and to the Windows Event Log, where it can be read in the Event Viewer,
// under Windows Logs > Application.
func fatal(format string, args ...any) {
	message := fmt.Sprintf(format, args...)

	log.Print(message)
	if events, err := eventlog.Open(eventSource); err == nil {
		events.Error(1, message)
		events.Close()
	}

	os.Exit(1)
}

func runService(service *LuxeService, isDebug bool) {
	if isDebug {
		err := debug.Run(service.name, service)
		if err != nil {
			fatal("Error running service in debug mode : %s", err.Error())
		}
	} else {
		err := svc.Run(service.name, service)
		if err != nil {
			fatal("Error running service in Service Control mode : %s", err.Error())
		}
	}
}

func main() {
	cfg, err := config.InitConfigFromEnvYaml()
	if err != nil {
		// The config could not be read, for example because config.local.yml is not in the root path.
		// Open the log file first, so that the reason is not lost: nothing can be shown on a console when this is a service.
		rootPath := ""
		if cfg != nil {
			rootPath = cfg.RootPath // The config from the environment is there, only the config file failed
		}
		if f, openErr := logger.OpenLogFile(rootPath, "debug.log"); openErr == nil {
			log.SetOutput(f)
		}
		fatal("failed to create config : %s", err.Error())
	}

	if err := pathUtils.Init(&cfg.RootPath); err != nil {
		fatal("failed to initialise the root path: %s", err.Error())
	}

	// The log file goes in the root path. When it cannot be opened there (the folder does not exist, or the account that the
	// service runs as may not write in it, as is common in C:\Program Files) another folder is used instead.
	f, err := logger.OpenLogFile(cfg.RootPath, "debug.log")
	if err != nil {
		fatal("error opening the log file : %v", err)
	}
	defer f.Close()

	log.SetOutput(f)

	usedFallbackFolder := logger.FollowLogFile(cfg, f) // The logger follows the log file to the folder that works

	loger, err := logger.Init(cfg)
	if err != nil {
		fatal("failed to create logger : %s", err.Error())
	}
	defer loger.Sync()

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

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.ContextTimeout)*time.Second)
	defer cancel()

	_, err = timeUtils.LoadLocation("Europe/Malta")
	if err != nil {
		loger.Warnf("Cron job - Failed to create location: %v", err)
		return
	}

	if err = db.InitRepo(); err != nil {
		fatal("failed to connect to database %s : %s", cfg.PostgresDatabase, err.Error())
	}

	// Web server
	webRouter := api.NewPublicAPIRouter()
	webServer := new(rest.Server)
	go func() {
		if err := webServer.Run(webRouter, cfg.ServerAddress); err != nil && err != http.ErrServerClosed {
			loger.Infof("error occured while running web server : %s", err.Error())
		}
	}()

	// Internal Server
	internalRouter := internalApi.NewInternalAPIRouter()
	internalServer := new(rest.Server)
	go func() {
		if err := internalServer.Run(internalRouter, cfg.InternalServerAddress); err != nil &&
			err != http.ErrServerClosed {
			loger.Infof("error occured while running internal server : %s", err.Error())
		}
	}()

	service := &LuxeService{
		name:           "luxe_service",
		cfg:            cfg,
		ctx:            ctx,
		logger:         loger,
		webServer:      webServer,
		internalServer: internalServer,
	}

	runService(service, false)
}
