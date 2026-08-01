package main

import (
	"os"
	"path"
	"runtime"
	"testing"
)

func TestFindConfigFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG config paths only apply on Linux")
	}
	xdgConfigHome := "/tmp/foo/bar"
	oldConfigHome, hadConfigHome := os.LookupEnv("XDG_CONFIG_HOME")
	_ = os.Unsetenv("XDG_CONFIG_HOME")
	t.Cleanup(func() {
		if hadConfigHome {
			_ = os.Setenv("XDG_CONFIG_HOME", oldConfigHome)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	})

	t.Run("Use default XDG_CONFIG_HOME without env being set", func(t *testing.T) {
		configFilePath, _, gotErr := FindConfigFile()
		if gotErr != nil {
			t.Errorf("FindConfigFile() failed: %v", gotErr)
			return
		}

		expectedPath := path.Join(os.Getenv("HOME"), ".config", "beatportdl", configFilename)

		if expectedPath != configFilePath {
			t.Errorf("Paths do not match %s != %s", expectedPath, configFilePath)
		}
	})

	t.Run("Use XDG_CONFIG_HOME with env being set", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", xdgConfigHome)

		configFilePath, _, gotErr := FindConfigFile()
		if gotErr != nil {
			t.Errorf("FindConfigFile() failed: %v", gotErr)
			return
		}

		expectedPath := path.Join(xdgConfigHome, "beatportdl", configFilename)

		if expectedPath != configFilePath {
			t.Errorf("Paths do not match %s != %s", expectedPath, configFilePath)
		}
	})
}

func TestFindCacheFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG state paths only apply on Linux")
	}
	xdgStateHome := "/tmp/foo/bar"
	oldStateHome, hadStateHome := os.LookupEnv("XDG_STATE_HOME")
	_ = os.Unsetenv("XDG_STATE_HOME")
	t.Cleanup(func() {
		if hadStateHome {
			_ = os.Setenv("XDG_STATE_HOME", oldStateHome)
		} else {
			_ = os.Unsetenv("XDG_STATE_HOME")
		}
	})

	t.Run("Use default XDG_STATE_HOME without env being set", func(t *testing.T) {
		cacheFilePath, _, gotErr := FindCacheFile()
		if gotErr != nil {
			t.Errorf("FindCacheFile() failed: %v", gotErr)
			return
		}

		expectedPath := path.Join(os.Getenv("HOME"), ".local/state", "beatportdl", cacheFilename)

		if expectedPath != cacheFilePath {
			t.Errorf("Paths do not match %s != %s", expectedPath, cacheFilePath)
		}
	})

	t.Run("Use XDG_STATE_HOME with env being set", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", xdgStateHome)

		cacheFilePath, _, gotErr := FindCacheFile()
		if gotErr != nil {
			t.Errorf("FindCacheFile() failed: %v", gotErr)
			return
		}

		expectedPath := path.Join(xdgStateHome, "beatportdl", cacheFilename)

		if expectedPath != cacheFilePath {
			t.Errorf("Paths do not match, %s != %s", expectedPath, cacheFilePath)
		}
	})
}
