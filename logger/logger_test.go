package logger

import (
	"Quote/config"
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// notAFolder returns a path inside a regular file, which can never be created as a folder
func notAFolder(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(file, "folder")
}

func TestOpenLogFileUsesTheRootPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root") // does not exist yet: it is created
	file, err := OpenLogFile(root, "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if want := filepath.Join(root, "debug.log"); file.Name() != want {
		t.Fatalf("the log file is %q, want %q", file.Name(), want)
	}
}

func TestOpenLogFileFallsBack(t *testing.T) {
	programData, temp := t.TempDir(), t.TempDir()
	t.Setenv("ProgramData", programData)
	t.Setenv("TMPDIR", temp) // the temp folder on Linux
	t.Setenv("TMP", temp)    // and on Windows
	t.Setenv("TEMP", temp)

	// The root path cannot be used: the log goes in %ProgramData%\LuxeQuoteSystem
	file, err := OpenLogFile(notAFolder(t), "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if want := filepath.Join(programData, folderName, "debug.log"); file.Name() != want {
		t.Fatalf("the log file is %q, want %q", file.Name(), want)
	}

	// Neither can %ProgramData%: the temp folder is the last resort
	t.Setenv("ProgramData", notAFolder(t))
	file, err = OpenLogFile(notAFolder(t), "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if want := filepath.Join(temp, "debug.log"); file.Name() != want {
		t.Fatalf("the log file is %q, want %q", file.Name(), want)
	}

	// An empty root path is skipped
	file, err = OpenLogFile("", "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
}

func TestOpenLogFileReportsEveryFailure(t *testing.T) {
	broken := notAFolder(t)
	t.Setenv("ProgramData", notAFolder(t))
	t.Setenv("TMPDIR", broken)
	t.Setenv("TMP", broken)
	t.Setenv("TEMP", broken)

	_, err := OpenLogFile(notAFolder(t), "debug.log")
	if err == nil {
		t.Fatal("expected an error when no folder can hold the log file")
	}
	// One failure for each of the 3 folders that were tried
	if got := strings.Count(err.Error(), ";"); got != 2 {
		t.Fatalf("expected the failures of the 3 folders in the error, got %q", err.Error())
	}
}

func TestOpenLogFileAppends(t *testing.T) {
	root := t.TempDir()
	for _, line := range []string{"first\n", "second\n"} {
		file, err := OpenLogFile(root, "debug.log")
		if err != nil {
			t.Fatal(err)
		}
		file.WriteString(line)
		file.Close()
	}
	content, _ := os.ReadFile(filepath.Join(root, "debug.log"))
	if string(content) != "first\nsecond\n" {
		t.Fatalf("the log file must be appended to, got %q", content)
	}
}

func TestNewLoggerWritesToTheRootPathOrAnAbsoluteFile(t *testing.T) {
	root := t.TempDir()
	read := func(path string) string {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}

	// A relative log file goes in the root path
	logger, err := NewLogger(&config.RentalConfig{LogLevel: "debug", LogOutput: "debug.log", RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("relative file")
	logger.Sync()
	if content := read(filepath.Join(root, "debug.log")); !strings.Contains(content, "relative file") {
		t.Fatalf("the message is not in the root path's log file: %q", content)
	}

	// An absolute log file is used as it is, wherever the root path is
	absolute := filepath.Join(t.TempDir(), "elsewhere.log")
	logger, err = NewLogger(&config.RentalConfig{LogLevel: "debug", LogOutput: absolute, RootPath: "/somewhere/else"})
	if err != nil {
		t.Fatal(err)
	}
	logger.Infow("absolute file", "user", "tester")
	logger.Sync()
	if content := read(absolute); !strings.Contains(content, "absolute file") || !strings.Contains(content, `"user":"tester"`) {
		t.Fatalf("the message is not in the absolute log file: %q", content)
	}
}

func TestNewLoggerLevel(t *testing.T) {
	if _, err := NewLogger(&config.RentalConfig{LogLevel: "nonsense", LogOutput: "stderr"}); err == nil {
		t.Fatal("an invalid log level must be an error")
	}
	if _, err := NewLogger(&config.RentalConfig{LogLevel: "info", LogOutput: "stderr"}); err != nil {
		t.Fatal(err)
	}
}

func TestFollowLogFile(t *testing.T) {
	programData := t.TempDir()
	t.Setenv("ProgramData", programData)

	// The log file is in the root path: nothing changes
	root := t.TempDir()
	file, err := OpenLogFile(root, "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	cfg := &config.RentalConfig{RootPath: root, LogOutput: "debug.log"}
	if FollowLogFile(cfg, file) || cfg.LogOutput != "debug.log" {
		t.Fatalf("the log file is in the root path, so nothing must change: %+v", cfg)
	}

	// The log file had to go elsewhere: the logger follows it
	cfg = &config.RentalConfig{RootPath: notAFolder(t), LogOutput: "debug.log"}
	file, err = OpenLogFile(cfg.RootPath, "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if !FollowLogFile(cfg, file) {
		t.Fatal("the log file is not in the root path, FollowLogFile must say so")
	}
	if want := filepath.Join(programData, folderName, "debug.log"); cfg.LogOutput != want {
		t.Fatalf("the logger writes to %q, want %q", cfg.LogOutput, want)
	}

	// A log file configured as stderr or as an absolute path is left alone
	for _, output := range []string{"stderr", filepath.Join(t.TempDir(), "own.log")} {
		cfg = &config.RentalConfig{RootPath: notAFolder(t), LogOutput: output}
		FollowLogFile(cfg, file)
		if cfg.LogOutput != output {
			t.Errorf("%q must be left as it is, got %q", output, cfg.LogOutput)
		}
	}
}

// The steps main() takes at startup, with a root path that cannot hold the log file (a service often may not write in
// C:\Program Files): the standard log and the structured logger must both end up in the same file in the folder that works.
func TestStartupWithAnUnusableRootPath(t *testing.T) {
	programData := t.TempDir()
	t.Setenv("ProgramData", programData)
	cfg := &config.RentalConfig{RootPath: notAFolder(t), LogOutput: "debug.log", LogLevel: "debug"}

	file, err := OpenLogFile(cfg.RootPath, "debug.log")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var standard bytes.Buffer
	log.SetOutput(io.MultiWriter(file, &standard))
	defer log.SetOutput(os.Stderr)

	fellBack := FollowLogFile(cfg, file)
	logger, err := NewLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	logger.Infow("Service initialising", "logFile", file.Name())
	if fellBack {
		logger.Warnf("The log file could not be opened in the root path %s, so %s is used instead", cfg.RootPath, file.Name())
	}
	log.Print("a plain message of the standard logger")
	logger.Sync()

	content, err := os.ReadFile(filepath.Join(programData, folderName, "debug.log"))
	if err != nil {
		t.Fatalf("there is no log file in the folder that works: %v", err)
	}
	for _, want := range []string{"Service initialising", "so " + file.Name() + " is used instead", "a plain message of the standard logger"} {
		if !strings.Contains(string(content), want) {
			t.Errorf("the log file does not contain %q:\n%s", want, content)
		}
	}
}
