package app

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"nexus.local/backend/internal/store"
	"nexus.local/backend/internal/tray"
	"nexus.local/backend/internal/update"
)

const releasesURL = update.ReleasesURL

var errCheckSkipped = errors.New("已跳过自动检查")

type updateSession struct {
	release                *update.Release
	path, checksum, status string
	progress               float64
	busy                   bool
}

func readUpdateState(base string) update.State {
	s := update.State{AutoCheck: true}
	if err := store.Read(filepath.Join(base, "update_state.json"), &s); err != nil {
		return update.State{AutoCheck: true}
	}
	return s
}

func changeUpdateState(base string, edit func(*update.State) error) error {
	return store.Change(filepath.Join(base, "update_state.json"), update.State{AutoCheck: true}, edit)
}

func checkRelease(ctx context.Context, base, version string, manual bool) (*update.Release, error) {
	now := time.Now()
	err := changeUpdateState(base, func(s *update.State) error {
		if !s.Due(now, manual) {
			return errCheckSkipped
		}
		s.LastCheck = unixSeconds(now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	release, err := update.Check(ctx, update.Repository, version)
	if release != nil && !readUpdateState(base).Notify(release.Tag, manual) {
		return nil, errCheckSkipped
	}
	return release, err
}

func (p *panel) updateFields() message {
	u := p.updater
	notes, label, action := "有新版本时会在此显示更新说明。", "检查更新", "check"
	if u.release != nil {
		notes, label, action = u.release.Notes, "下载更新", "download"
	}
	if u.path != "" {
		label, action = "立即安装", "install"
	}
	status := u.status
	if status == "" {
		status = "点击「检查更新」获取最新正式版本。"
	}
	return message{"version": p.version, "hasUpdate": u.release != nil, "updateStatus": status, "updateNotes": notes,
		"updateProgress": u.progress, "updatePrimaryLabel": label, "updatePrimaryEnabled": !u.busy,
		"canIgnoreUpdate": u.release != nil && !u.busy, "updateAction": action}
}

func (p *panel) sendUpdate() {
	fields := p.updateFields()
	fields["type"] = "updateState"
	p.send(fields)
}

func (p *panel) openUpdates() {
	p.send(message{"type": "show"})
	p.send(message{"type": "openSettings", "page": "updates"})
}

func (p *panel) checkUpdate(force bool) {
	if p.updater.busy {
		return
	}
	p.updater.busy = true
	if force {
		p.updater.status = "正在检查更新…"
		p.sendUpdate()
	}
	go func() {
		release, err := checkRelease(p.ctx, p.base, p.version, force)
		p.finish(func() {
			p.updater.busy = false
			switch {
			case errors.Is(err, errCheckSkipped):
			case err != nil:
				if force {
					p.updater.status = err.Error()
				}
			case release != nil:
				if p.updater.release == nil || p.updater.release.Tag != release.Tag {
					p.updater.path, p.updater.checksum, p.updater.progress = "", "", 0
				}
				p.updater.release, p.updater.status = release, "发现新版本 "+release.Tag
			case force:
				p.updater = updateSession{status: "当前已是最新版本"}
			}
			p.sendUpdate()
		})
	}()
}

func (p *panel) downloadUpdate() {
	u := &p.updater
	if u.busy || u.release == nil {
		return
	}
	u.busy, u.status, u.progress = true, "正在下载安装包…", 0
	p.sendUpdate()
	release := u.release
	go func() {
		last := time.Time{}
		path, checksum, err := update.Download(p.ctx, release, "", func(bytes, total int64) {
			if total <= 0 || (time.Since(last) < 200*time.Millisecond && bytes < total) {
				return
			}
			last = time.Now()
			value := 100 * float64(bytes) / float64(total)
			p.finish(func() { p.updater.progress = value; p.sendUpdate() })
		})
		p.finish(func() {
			p.updater.busy = false
			if err != nil {
				p.updater.status, p.updater.progress = err.Error(), 0
			} else {
				p.updater.path, p.updater.checksum, p.updater.status, p.updater.progress = path, checksum, "已校验安装包，可以安装。", 100
			}
			p.sendUpdate()
		})
	}()
}

func (p *panel) handleUpdate(event action) {
	u := &p.updater
	switch event.Name {
	case "updateAuto":
		err := changeUpdateState(p.base, func(s *update.State) error { s.AutoCheck = event.Enabled; return nil })
		if err != nil {
			p.toolFeedback("", err)
		}
	case "updateCheck":
		p.checkUpdate(event.Manual)
	case "updatePrimary":
		if u.busy {
			return
		}
		if u.release == nil {
			p.checkUpdate(true)
		} else if u.path == "" {
			p.downloadUpdate()
		}
	case "updateIgnore":
		if u.busy || u.release == nil {
			return
		}
		if err := changeUpdateState(p.base, func(s *update.State) error { s.IgnoredTag = u.release.Tag; return nil }); err != nil {
			u.status = err.Error()
		} else {
			*u = updateSession{status: "已忽略此版本"}
		}
		p.sendUpdate()
	case "updateInstall":
		if u.busy || u.path == "" || u.release == nil {
			return
		}
		if err := update.LaunchInstaller(u.path, u.release, u.checksum, p.base); err != nil {
			u.status = err.Error()
			if errors.Is(err, update.ErrInstallFile) {
				u.path, u.checksum, u.progress = "", "", 0
			}
			p.sendUpdate()
		} else {
			tray.RequestQuit(p.base)
			p.send(message{"type": "close"})
		}
	}
}
