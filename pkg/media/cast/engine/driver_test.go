package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func lay(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFindDriver(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
		want  Driver
	}{
		{
			"adreno",
			[]string{"eglSubDriverAndroid.so", "libEGL_adreno.so", "libGLESv1_CM_adreno.so", "libGLESv2_adreno.so"},
			Driver{EGL: "libEGL_adreno.so", GLES: "libGLESv2_adreno.so"},
		},
		{
			"mtk",
			[]string{"libEGL_mtk.so", "libGLESv1_CM_mtk.so", "libGLESv2_mtk.so"},
			Driver{EGL: "libEGL_mtk.so", GLES: "libGLESv2_mtk.so"},
		},
		{"mali", []string{"egl.cfg", "libGLES_mali.so"}, Driver{EGL: "libGLES_mali.so", GLES: "libGLES_mali.so"}},
		{"software only", []string{"egl.cfg", "libGLES_android.so"}, Driver{}},
		{"half a pair", []string{"libEGL_adreno.so"}, Driver{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := findDriver([]string{lay(t, tc.files...)}); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFindDriverSearchesInOrder(t *testing.T) {
	vendor := lay(t, "libGLES_mali.so")
	system := lay(t, "libGLES_android.so")
	if got := findDriver(
		[]string{filepath.Join(vendor, "missing"), system, vendor},
	); got.EGL != "libGLES_mali.so" {
		t.Fatalf("got %+v", got)
	}
}

func TestDriverEnv(t *testing.T) {
	if env := (Driver{}).env(); env != nil {
		t.Fatalf("software driver set %v", env)
	}
	env := Driver{EGL: "libEGL_mtk.so", GLES: "libGLESv2_mtk.so"}.env()
	if len(env) != 2 || env[0] != "LIBEGL=libEGL_mtk.so" || env[1] != "LIBGLESV2=libGLESv2_mtk.so" {
		t.Fatalf("got %v", env)
	}
}
