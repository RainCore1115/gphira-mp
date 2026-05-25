package server

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/fsnotify/fsnotify"
)

type ConfigWatcher struct {
	path   string
	mu     sync.RWMutex
	config ServerConfig

	watcher *fsnotify.Watcher
	stopCh  chan struct{}

	onChange func(ServerConfig, ServerConfig)
}

func NewConfigWatcher(path string, initial ServerConfig) (*ConfigWatcher, error) {
	absPath := path
	if !filepath.IsAbs(path) {
		var err error
		absPath, err = filepath.Abs(path)
		if err != nil {
			return nil, err
		}
	}

	if _, err := os.Stat(absPath); err != nil {
		return nil, fmt.Errorf("配置文件不存在: %s", absPath)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	if err := watcher.Add(absPath); err != nil {
		watcher.Close()
		return nil, err
	}

	cw := &ConfigWatcher{
		path:    absPath,
		config:  initial,
		watcher: watcher,
		stopCh:  make(chan struct{}),
	}

	go cw.watchLoop()
	return cw, nil
}

func (cw *ConfigWatcher) Get() ServerConfig {
	cw.mu.RLock()
	defer cw.mu.RUnlock()
	return cw.config
}

func (cw *ConfigWatcher) OnChange(fn func(oldCfg, newCfg ServerConfig)) {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	cw.onChange = fn
}

func (cw *ConfigWatcher) Stop() {
	close(cw.stopCh)
	cw.watcher.Close()
}

func (cw *ConfigWatcher) watchLoop() {
	for {
		select {
		case event, ok := <-cw.watcher.Events:
			if !ok {
				return
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
				cw.reloadConfig()
			}
		case err, ok := <-cw.watcher.Errors:
			if !ok {
				return
			}
			log.Printf("配置文件监听错误: %v", err)
		case <-cw.stopCh:
			return
		}
	}
}

func (cw *ConfigWatcher) reloadConfig() {
	newConfig, err := LoadConfig(cw.path)
	if err != nil {
		log.Printf("重载配置失败: %v", err)
		return
	}

	cw.mu.Lock()
	oldConfig := cw.config
	cw.config = newConfig
	onChange := cw.onChange
	cw.mu.Unlock()

	log.Printf("配置已热重载 (来自: %s)", cw.path)

	if onChange != nil {
		onChange(oldConfig, newConfig)
	}
}

func GetConfigPath(configPath string) string {
	if configPath != "" {
		return configPath
	}
	if home := os.Getenv("PHIRA_MP_HOME"); home != "" {
		return filepath.Join(home, "server_config.yml")
	}
	return "server_config.yml"
}