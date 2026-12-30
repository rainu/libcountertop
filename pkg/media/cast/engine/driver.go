package engine

import (
	"os"
	"strings"
)

type Driver struct {
	EGL, GLES string
}

const androidSoftware = "libGLES_android.so"

var driverDirs = []string{"/vendor/lib/egl", "/system/lib/egl"}

func FindDriver() Driver { return findDriver(driverDirs) }

func findDriver(dirs []string) Driver {
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var egl, gles string
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(name, ".so") || name == androidSoftware {
				continue
			}
			switch {
			case strings.HasPrefix(name, "libGLES_"):
				return Driver{EGL: name, GLES: name}
			case strings.HasPrefix(name, "libEGL_"):
				egl = name
			case strings.HasPrefix(name, "libGLESv2_"):
				gles = name
			}
		}
		if egl != "" && gles != "" {
			return Driver{EGL: egl, GLES: gles}
		}
	}
	return Driver{}
}

func (d Driver) env() []string {
	if d.EGL == "" || d.GLES == "" {
		return nil
	}
	return []string{"LIBEGL=" + d.EGL, "LIBGLESV2=" + d.GLES}
}
