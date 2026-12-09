package logger

import (
	"Quote/config"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var logger *zap.SugaredLogger

func GetInstance() *zap.SugaredLogger {
	return logger
}

func Init(cfg *config.RentalConfig) (*zap.SugaredLogger, error) {
	if logger == nil {
		var err error
		logger, err = NewLogger(cfg)
		return logger, err
	}

	return logger, nil
}

func NewLogger(cfg *config.RentalConfig) (*zap.SugaredLogger, error) {
	// Log level parsing
	logLevel, err := zap.ParseAtomicLevel(cfg.LogLevel)
	if err != nil {
		return nil, err
	}

	output := cfg.LogOutput
	if output != "stderr" && !filepath.IsAbs(output) {
		// A relative log file goes in the root path; an absolute one is used as it is
		output = filepath.Join(cfg.RootPath, output)
	}

	zapCFG := zap.Config{
		Encoding:         "json",
		Level:            logLevel,
		OutputPaths:      []string{output},
		ErrorOutputPaths: []string{output},
		EncoderConfig: zapcore.EncoderConfig{
			MessageKey: "message",

			LevelKey:    "level",
			EncodeLevel: zapcore.CapitalLevelEncoder,

			TimeKey:    "time",
			EncodeTime: zapcore.ISO8601TimeEncoder,

			CallerKey:    "caller",
			EncodeCaller: zapcore.ShortCallerEncoder,
		},
	}

	logger, err := zapCFG.Build()
	if err != nil {
		return nil, err
	}

	sugaredLogger := logger.Sugar()

	return sugaredLogger, nil
}

// folderName is the name of the folder, inside %ProgramData%, that is used when the root path cannot hold the log file.
const folderName = "LuxeQuoteSystem"

// logFolders returns the folders the log file is tried in, best first: the root path, then folders that a service
// can normally write to even when it cannot write in the root path (for example C:\Program Files).
func logFolders(rootPath string) []string {
	folders := []string{}
	if rootPath != "" {
		folders = append(folders, rootPath)
	}
	if programData := os.Getenv("ProgramData"); programData != "" {
		folders = append(folders, filepath.Join(programData, folderName))
	}

	return append(folders, os.TempDir())
}

// OpenLogFile opens the log file with the given name, creating it when needed, and appends to it.
//
// The root path is tried first. When the log file cannot be opened there (the folder does not exist, or the account that
// the service runs as is not allowed to write in it) the next folder is tried, so that the service does not run without
// a log. The folder that was used is the one of the returned file: filepath.Dir(file.Name()).
func OpenLogFile(rootPath, fileName string) (*os.File, error) {
	failures := []string{}
	for _, folder := range logFolders(rootPath) {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			failures = append(failures, err.Error())
			continue
		}

		file, err := os.OpenFile(filepath.Join(folder, fileName), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o666)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}

		return file, nil
	}

	return nil, errors.New("cannot open the log file: " + strings.Join(failures, "; "))
}

// FollowLogFile makes the logger write next to the given log file, which OpenLogFile may have had to open in another
// folder than the root path. It returns true when that is the case. A log file that is configured as an absolute path,
// or as "stderr", is left as it is.
func FollowLogFile(cfg *config.RentalConfig, logFile *os.File) (fellBack bool) {
	logFolder := filepath.Dir(logFile.Name())
	fellBack = filepath.Clean(logFolder) != filepath.Clean(cfg.RootPath)

	if fellBack && cfg.LogOutput != "stderr" && !filepath.IsAbs(cfg.LogOutput) {
		cfg.LogOutput = filepath.Join(logFolder, cfg.LogOutput)
	}

	return fellBack
}
