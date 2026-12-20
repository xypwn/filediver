package extensions

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/util"
)

type Manager struct {
	dir string

	Extensions      []*Extension
	PresentVersions map[string]string
}

func NewManager(dir, filediverVersion string) (*Manager, error) {
	m := &Manager{
		dir:             dir,
		PresentVersions: make(map[string]string),
	}
	if ext, err := FFmpeg(); err == nil {
		m.Extensions = append(m.Extensions, ext)
	} else {
		return nil, err
	}
	if ext, err := FilediverScripts(filediverVersion); err == nil {
		m.Extensions = append(m.Extensions, ext)
	} else {
		return nil, err
	}

	if err := m.RefreshPresentVersions(); err != nil {
		return nil, err
	}

	return m, nil
}

func (m *Manager) ExtensionByName(name string) (*Extension, bool) {
	i := slices.IndexFunc(m.Extensions, func(ext *Extension) bool { return ext.Name == name })
	if i == -1 {
		return nil, false
	}
	return m.Extensions[i], true
}

func (m *Manager) MustExtensionByName(name string) *Extension {
	ext, ok := m.ExtensionByName(name)
	if !ok {
		panic(fmt.Sprintf("extension %q not found", name))
	}
	return ext
}

func (m *Manager) RefreshPresentVersions() error {
	for _, ext := range m.Extensions {
		ver, err := ext.GetInstalledVersion(filepath.Join(m.dir, ext.Subdir))
		if err != nil {
			return err
		}
		m.PresentVersions[ext.Name] = ver
	}
	return nil
}

func (m *Manager) AddInstalledExtensionsToRunner(runner *exec.Runner) error {
	for _, ext := range m.Extensions {
		if m.PresentVersions[ext.Name] != "" {
			if err := ext.AddToRunner(runner, filepath.Join(m.dir, ext.Subdir)); err != nil {
				return err
			}
		}
	}
	return nil
}

// GoInstallTask starts installing/updating the given extension(s) and returns the
// task.
//
// Automatically acquires [Manager.Lock].
func (m *Manager) GoInstallTask(ctx context.Context, extNameInTaskName bool, extensionNames ...string) (*util.Task[struct{}], error) {
	var exts []*Extension
	for _, name := range extensionNames {
		ext, ok := m.ExtensionByName(name)
		if !ok {
			return nil, fmt.Errorf("no extension with name %q", name)
		}
		exts = append(exts, ext)
	}

	return util.GoTask(ctx, func(ctx util.ProgressContext) (struct{}, error) {
		for _, ext := range exts {
			if extNameInTaskName {
				ctx.PushTask(ext.PrettyName)
			}
			if err := ext.Install(ctx, filepath.Join(m.dir, ext.Subdir)); err != nil {
				return struct{}{}, err
			}
			if extNameInTaskName {
				ctx.PopTask()
			}
		}
		return struct{}{}, nil
	}), nil
}
