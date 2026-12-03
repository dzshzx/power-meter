package updater

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/settings"
)

// Phase 表示自更新状态机的当前阶段。
type Phase uint8

const (
	PhaseIdle Phase = iota
	PhaseChecking
	PhaseUpToDate
	PhaseAvailable
	PhaseDownloading
	PhaseVerifying
	PhaseInstalling
	PhaseError
)

// State 保存面向界面和托盘菜单的只读自更新快照。
type State struct {
	CurrentVersion string
	Phase          Phase
	HasBadge       bool
	DialogOpen     bool
	LatestVersion  string
	PublishedAt    string
	Changelog      string
	Progress       float32
	ProgressText   string
	ErrorText      string
}

// Busy 报告当前是否处于下载、校验或安装中。
func (s State) Busy() bool {
	return s.Phase == PhaseDownloading || s.Phase == PhaseVerifying || s.Phase == PhaseInstalling
}

// ManualOutcome 表示一次手动检查更新的结果类别。
type ManualOutcome uint8

const (
	OutcomeNone ManualOutcome = iota
	OutcomeAvailable
	OutcomeUpToDate
	OutcomeError
)

// ManualResult 描述手动检查完成后的通知负载。
type ManualResult struct {
	Outcome        ManualOutcome
	CurrentVersion string
	LatestVersion  string
	ErrorText      string
}

// Config 定义 Manager 所需的外部依赖与回调；未设置项使用默认实现。
type Config struct {
	CurrentVersion string
	Mode           InstallMode
	Sources        []MetadataSource
	Client         *http.Client
	CacheDir       string
	Location       *time.Location
	ReadSkipped    func() string
	SaveSkipped    func(string) error
	Apply          func(ctx context.Context, path, wantSHA256 string, mode InstallMode) error
	OnChange       func(State)
	OnManualResult func(ManualResult)
	OnInstalled    func()
}

// Manager 协调自动/手动检查、跳过、稍后与下载安装流程，所有公开方法均并发安全。
type Manager struct {
	cfg     Config
	current Semver
	ctx     context.Context
	cancel  context.CancelFunc

	mu          sync.Mutex
	state       State
	manifest    *Manifest
	autoChecked bool
	checking    bool
	manualWait  bool
	installing  bool
}

// NewManager 创建自更新状态机；无效的 CurrentVersion 会回退为 0.0.0。
func NewManager(cfg Config) *Manager {
	current, err := ParseVersion(cfg.CurrentVersion)
	if err != nil {
		current = Semver{}
	}
	cfg.CurrentVersion = current.String()
	if len(cfg.Sources) == 0 {
		cfg.Sources = DefaultMetadataSources()
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = defaultCacheDir()
	}
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	if cfg.ReadSkipped == nil {
		cfg.ReadSkipped = settings.SkippedVersion
	}
	if cfg.SaveSkipped == nil {
		cfg.SaveSkipped = settings.SaveSkippedVersion
	}
	if cfg.Apply == nil {
		cfg.Apply = Apply
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		cfg:     cfg,
		current: current,
		ctx:     ctx,
		cancel:  cancel,
		state:   State{CurrentVersion: cfg.CurrentVersion},
	}
}

func defaultCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "power-meter", "updates")
}

// State 返回当前状态快照。
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Close 取消进行中的网络与安装请求。
func (m *Manager) Close() {
	m.cancel()
}

// CheckAuto 发起一次静默自动检查：开发版（0.0.0）跳过，且每个进程最多执行一次。
func (m *Manager) CheckAuto() {
	if m.current.IsDev() {
		return
	}
	m.mu.Lock()
	if m.autoChecked || m.checking || m.installing {
		m.mu.Unlock()
		return
	}
	m.autoChecked = true
	m.checking = true
	m.mu.Unlock()

	go m.runCheck()
}

// CheckManual 发起手动检查更新：强制重新请求并绕过 SkippedVersion；
// 若已有检查进行中则直接复用该会话并在完成后发送手动结果通知；
// 若当前正在下载/校验/安装，则仅重新打开进度弹层。
func (m *Manager) CheckManual() {
	m.mu.Lock()
	if m.installing || m.state.Busy() {
		m.state.DialogOpen = true
		snap := m.state
		m.mu.Unlock()
		m.notifyChange(snap)
		return
	}
	m.manualWait = true
	m.state.Phase = PhaseChecking
	m.state.ErrorText = ""
	snap := m.state
	startNew := !m.checking
	if startNew {
		m.checking = true
	}
	m.mu.Unlock()

	m.notifyChange(snap)
	if startNew {
		go m.runCheck()
	}
}

func (m *Manager) runCheck() {
	ua := "PowerMeter/" + m.cfg.CurrentVersion
	manifest, err := FetchManifest(m.ctx, m.cfg.Client, m.cfg.Sources, ua)

	var (
		snap   State
		manual bool
		res    ManualResult
	)
	m.mu.Lock()
	m.checking = false
	manual = m.manualWait
	m.manualWait = false
	if m.ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	snap, res = m.applyCheckResultLocked(manifest, err, manual)
	m.mu.Unlock()

	m.notifyChange(snap)
	if manual && m.cfg.OnManualResult != nil {
		m.cfg.OnManualResult(res)
	}
}

func (m *Manager) applyCheckResultLocked(manifest *Manifest, err error, manual bool) (State, ManualResult) {
	if err != nil {
		if manual {
			m.state.Phase = PhaseError
			m.state.ErrorText = err.Error()
			m.state.DialogOpen = false
			return m.state, ManualResult{
				Outcome:        OutcomeError,
				CurrentVersion: m.cfg.CurrentVersion,
				ErrorText:      err.Error(),
			}
		}
		return m.state, ManualResult{}
	}
	remote, parseErr := ParseVersion(manifest.Version)
	if parseErr != nil || remote.Compare(m.current) <= 0 {
		m.manifest = nil
		m.state.HasBadge = false
		m.state.LatestVersion = ""
		m.state.PublishedAt = ""
		m.state.Changelog = ""
		m.state.ErrorText = ""
		m.state.DialogOpen = false
		if manual {
			m.state.Phase = PhaseUpToDate
		} else {
			m.state.Phase = PhaseIdle
		}
		return m.state, ManualResult{
			Outcome:        OutcomeUpToDate,
			CurrentVersion: m.cfg.CurrentVersion,
		}
	}
	if !manual && m.isSkipped(remote) {
		m.state.Phase = PhaseIdle
		m.state.HasBadge = false
		return m.state, ManualResult{}
	}
	m.manifest = manifest
	m.state.Phase = PhaseAvailable
	m.state.HasBadge = true
	m.state.LatestVersion = remote.String()
	m.state.PublishedAt = FormatPublishedAt(manifest.PublishedAt, m.cfg.Location)
	m.state.Changelog = CleanChangelog(manifest.Changelog)
	m.state.ErrorText = ""
	m.state.Progress = 0
	m.state.ProgressText = ""
	if manual {
		m.state.DialogOpen = true
	}
	return m.state, ManualResult{
		Outcome:        OutcomeAvailable,
		CurrentVersion: m.cfg.CurrentVersion,
		LatestVersion:  remote.String(),
	}
}

func (m *Manager) isSkipped(remote Semver) bool {
	skipped, err := ParseVersion(m.cfg.ReadSkipped())
	return err == nil && skipped.Compare(remote) == 0
}

// Skip 记录当前发现的新版本为跳过，关闭弹层并清除红点。
func (m *Manager) Skip() {
	m.mu.Lock()
	if m.installing || m.state.Busy() || m.state.LatestVersion == "" {
		m.mu.Unlock()
		return
	}
	ver := m.state.LatestVersion
	m.state.DialogOpen = false
	m.state.HasBadge = false
	m.state.Phase = PhaseIdle
	m.state.ErrorText = ""
	snap := m.state
	m.mu.Unlock()

	_ = m.cfg.SaveSkipped(ver)
	m.notifyChange(snap)
}

// Dismiss 关闭更新弹层，但保留新版本红点提示。
func (m *Manager) Dismiss() {
	m.mu.Lock()
	if m.installing || m.state.Busy() {
		m.mu.Unlock()
		return
	}
	m.state.DialogOpen = false
	if m.state.Phase == PhaseError && m.manifest != nil {
		m.state.Phase = PhaseAvailable
		m.state.ErrorText = ""
	}
	snap := m.state
	m.mu.Unlock()

	m.notifyChange(snap)
}

// StartDownloadAndInstall 启动单飞下载、校验并安装当前已发现的新版本。
func (m *Manager) StartDownloadAndInstall() {
	m.mu.Lock()
	if m.installing || m.state.Busy() || m.manifest == nil {
		m.mu.Unlock()
		return
	}
	asset := m.selectAssetLocked()
	m.installing = true
	m.state.Phase = PhaseDownloading
	m.state.DialogOpen = true
	m.state.Progress = 0
	m.state.ProgressText = ""
	m.state.ErrorText = ""
	snap := m.state
	m.mu.Unlock()

	m.notifyChange(snap)
	go m.runInstall(asset)
}

func (m *Manager) selectAssetLocked() Asset {
	if m.cfg.Mode == ModeInstaller {
		return m.manifest.Assets.Installer
	}
	return m.manifest.Assets.Portable
}

func (m *Manager) runInstall(asset Asset) {
	filePath, err := Download(m.ctx, m.cfg.Client, asset, m.cfg.CacheDir, m.onDownloadProgress)
	if err != nil {
		m.failInstall("下载失败：{0}", err)
		return
	}
	m.setPhase(PhaseVerifying, 1, "")
	if err := VerifyFile(filePath, asset.SHA256); err != nil {
		_ = os.Remove(filePath)
		m.failInstall("校验失败：{0}", err)
		return
	}
	m.setPhase(PhaseInstalling, 1, "")
	if err := m.cfg.Apply(m.ctx, filePath, asset.SHA256, m.cfg.Mode); err != nil {
		m.failInstall("安装失败：{0}", err)
		return
	}
	m.mu.Lock()
	m.installing = false
	m.mu.Unlock()
	if m.cfg.OnInstalled != nil {
		m.cfg.OnInstalled()
	}
}

func (m *Manager) onDownloadProgress(p Progress) {
	m.mu.Lock()
	if !m.installing || m.state.Phase != PhaseDownloading {
		m.mu.Unlock()
		return
	}
	m.state.Progress = p.Fraction
	m.state.ProgressText = p.PercentText
	snap := m.state
	m.mu.Unlock()
	m.notifyChange(snap)
}

func (m *Manager) setPhase(phase Phase, progress float32, text string) {
	m.mu.Lock()
	m.state.Phase = phase
	m.state.Progress = progress
	m.state.ProgressText = text
	snap := m.state
	m.mu.Unlock()
	m.notifyChange(snap)
}

func (m *Manager) failInstall(formatKey string, err error) {
	if errors.Is(err, context.Canceled) && m.ctx.Err() != nil {
		m.mu.Lock()
		m.installing = false
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	m.installing = false
	m.state.Phase = PhaseError
	m.state.DialogOpen = true
	m.state.ErrorText = i18n.Format(formatKey, err.Error())
	snap := m.state
	m.mu.Unlock()
	m.notifyChange(snap)
}

func (m *Manager) notifyChange(snap State) {
	if m.cfg.OnChange != nil {
		m.cfg.OnChange(snap)
	}
}
