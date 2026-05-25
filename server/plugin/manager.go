package plugin

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type ManagerConfig struct {
	PluginDir   string
	Enabled     []string
	MaxRestarts int
	HistorySize int
}

func DefaultManagerConfig() ManagerConfig {
	return ManagerConfig{
		PluginDir:   "plugins",
		Enabled:     nil,
		MaxRestarts: 3,
		HistorySize: 1000,
	}
}

type PluginManager struct {
	cfg    ManagerConfig
	bus    *EventBus
	server IServerBridge

	mu      sync.RWMutex
	plugins map[string]*ManagedPlugin
}

type ManagedPlugin struct {
	Process    *PluginProcess
	Config     PluginManifest
	Restarts   int
	LastError  error
	StartedAt  time.Time
	StoppedAt  time.Time
}

type PluginManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Executable  string `json:"executable"`
	Args        []string `json:"args,omitempty"`
	AutoStart   bool   `json:"auto_start"`
}

type IServerBridge interface {
	GetStats() map[string]interface{}
}

func NewPluginManager(cfg ManagerConfig, server IServerBridge) *PluginManager {
	return &PluginManager{
		cfg:     cfg,
		bus:     NewEventBus(cfg.HistorySize),
		server:  server,
		plugins: make(map[string]*ManagedPlugin),
	}
}

func (m *PluginManager) Bus() *EventBus {
	return m.bus
}

func (m *PluginManager) StartAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entries, err := os.ReadDir(m.cfg.PluginDir)
	if err != nil {
		if os.IsNotExist(err) {
			log.Printf("[Plugin] 插件目录不存在: %s, 跳过加载", m.cfg.PluginDir)
			return nil
		}
		return fmt.Errorf("读取插件目录失败: %w", err)
	}

	loaded := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		pluginPath := filepath.Join(m.cfg.PluginDir, entry.Name())
		manifestPath := filepath.Join(pluginPath, "manifest.json")

		manifest, err := m.loadManifest(manifestPath)
		if err != nil {
			log.Printf("[Plugin] 跳过 %s: %v", entry.Name(), err)
			continue
		}

		if !m.isEnabled(manifest.Name) {
			log.Printf("[Plugin] %s 未在启用列表中，跳过", manifest.Name)
			continue
		}

		if err := m.startPlugin(pluginPath, manifest); err != nil {
			log.Printf("[Plugin] 启动 %s 失败: %v", manifest.Name, err)
			continue
		}

		loaded++
		log.Printf("[Plugin] 已加载: %s v%s (%s)", manifest.Name, manifest.Version, manifest.Description)
	}

	log.Printf("[Plugin] 共加载 %d 个插件", loaded)

	m.bus.PublishAsync(&EventData{
		Type: EventServerStart,
		Extra: map[string]interface{}{
			"plugins_loaded": loaded,
		},
	})

	return nil
}

func (m *PluginManager) loadManifest(path string) (*PluginManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取 manifest.json: %w", err)
	}

	var manifest PluginManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("manifest.json 格式错误: %w", err)
	}

	if manifest.Name == "" {
		return nil, fmt.Errorf("manifest.json 缺少 'name' 字段")
	}
	if manifest.Executable == "" {
		return nil, fmt.Errorf("manifest.json 缺少 'executable' 字段")
	}

	return &manifest, nil
}

func (m *PluginManager) isEnabled(name string) bool {
	if len(m.cfg.Enabled) == 0 {
		return true
	}
	for _, n := range m.cfg.Enabled {
		if n == name {
			return true
		}
	}
	return false
}

func (m *PluginManager) startPlugin(basePath string, manifest *PluginManifest) error {
	execPath := filepath.Join(basePath, manifest.Executable)
	if _, err := os.Stat(execPath); os.IsNotExist(err) {
		return fmt.Errorf("可执行文件不存在: %s", execPath)
	}

	args := append([]string{}, manifest.Args...)
	cmd := exec.Command(execPath, args...)
	cmd.Dir = basePath
	cmd.Stderr = nil

	proc := NewPluginProcess(manifest.Name, execPath, args...)
	proc.SetCommand(cmd)
	proc.Name = manifest.Name
	proc.Version = manifest.Version

	if err := proc.Start(); err != nil {
		return err
	}

	manage := &ManagedPlugin{
		Process:   proc,
		Config:    *manifest,
		StartedAt: time.Now(),
	}

	proc.SetOnStop(func() {
		m.bus.UnsubscribeAll(proc)
	})

	m.plugins[manifest.Name] = manage

	go m.runHandshake(proc)

	return nil
}

func (m *PluginManager) runHandshake(proc *PluginProcess) {
	time.Sleep(200 * time.Millisecond)

	if !proc.IsRunning() {
		log.Printf("[Plugin] %s 握手前已退出", proc.Name)
		return
	}

	req, err := proc.reader.ReadRegister()
	if err != nil {
		log.Printf("[Plugin] %s 握手失败: %v", proc.Name, err)
		return
	}

	if req.Type != EventPluginRegister {
		log.Printf("[Plugin] %s 握手消息类型错误: %s", proc.Name, req.Type)
		return
	}

	proc.Name = req.PluginName
	proc.Version = req.PluginVersion
	proc.SetSubscriptions(req.Subscriptions)

	resp := &RegisterResponse{
		Success:      true,
		ServerName:   "phira-mp",
		ServerVersion: "1.0.0",
	}
	proc.writer.WriteRegisterResponse(resp)

	m.bus.Subscribe(proc, req.Subscriptions)

	log.Printf("[Plugin] %s v%s 握手成功, 订阅事件: %v", proc.Name, proc.Version, req.Subscriptions)
}

func (m *PluginManager) StopAll() {
	m.bus.PublishAsync(&EventData{
		Type: EventServerStop,
	})

	m.mu.Lock()
	defer m.mu.Unlock()

	for name, managed := range m.plugins {
		log.Printf("[Plugin] 停止 %s...", name)
		managed.Process.Stop()
		managed.StoppedAt = time.Now()
	}
	m.plugins = make(map[string]*ManagedPlugin)
}

func (m *PluginManager) LoadPlugin(basePath, manifestPath string) error {
	manifest, err := m.loadManifest(manifestPath)
	if err != nil {
		return err
	}

	m.mu.Lock()
	if existing, ok := m.plugins[manifest.Name]; ok {
		if existing.Process.IsRunning() {
			m.mu.Unlock()
			return fmt.Errorf("插件 %s 已在运行中", manifest.Name)
		}
	}
	m.mu.Unlock()

	return m.startPlugin(basePath, manifest)
}

func (m *PluginManager) UnloadPlugin(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	managed, ok := m.plugins[name]
	if !ok {
		return fmt.Errorf("插件 %s 未加载", name)
	}

	managed.Process.Stop()
	delete(m.plugins, name)
	return nil
}

func (m *PluginManager) ReloadPlugin(name string) error {
	m.mu.Lock()
	managed, ok := m.plugins[name]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("插件 %s 未加载", name)
	}

	manifest := managed.Config
	basePath := filepath.Join(m.cfg.PluginDir, name)
	managed.Process.Stop()
	delete(m.plugins, name)
	m.mu.Unlock()

	return m.startPlugin(basePath, &manifest)
}

func (m *PluginManager) RestartPlugin(name string) error {
	m.mu.Lock()
	managed, ok := m.plugins[name]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("插件 %s 未加载", name)
	}

	if managed.Restarts >= m.cfg.MaxRestarts {
		m.mu.Unlock()
		return fmt.Errorf("插件 %s 已达最大重启次数 (%d)", name, m.cfg.MaxRestarts)
	}

	manifest := managed.Config
	basePath := filepath.Join(m.cfg.PluginDir, name)
	managed.Process.Stop()
	managed.Restarts++
	m.mu.Unlock()

	return m.startPlugin(basePath, &manifest)
}

func (m *PluginManager) GetPlugins() []ManagedPlugin {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]ManagedPlugin, 0, len(m.plugins))
	for _, p := range m.plugins {
		result = append(result, *p)
	}
	return result
}

func (m *PluginManager) GetPlugin(name string) *ManagedPlugin {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if p, ok := m.plugins[name]; ok {
		return p
	}
	return nil
}