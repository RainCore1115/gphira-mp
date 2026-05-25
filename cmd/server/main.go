package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"phira-mp/server"
	"phira-mp/server/cli"
)

type cliAdapter struct {
	srv *server.Server
}

func (a *cliAdapter) GetAllRooms() []interface{} {
	rooms := a.srv.GetAllRooms()
	result := make([]interface{}, len(rooms))
	for i, r := range rooms {
		result[i] = r
	}
	return result
}

func (a *cliAdapter) GetAllUsers() []interface{} {
	users := a.srv.GetAllUsers()
	result := make([]interface{}, len(users))
	for i, u := range users {
		result[i] = u
	}
	return result
}

func (a *cliAdapter) KickUser(userID int32) error  { return a.srv.KickUser(userID) }
func (a *cliAdapter) BanUser(userID int32) error   { return a.srv.BanUser(userID) }
func (a *cliAdapter) UnbanUser(userID int32) error { return a.srv.UnbanUser(userID) }
func (a *cliAdapter) BanRoomUser(roomID string, userID int32) error {
	return a.srv.BanRoomUser(roomID, userID)
}
func (a *cliAdapter) UnbanRoomUser(roomID string, userID int32) error {
	return a.srv.UnbanRoomUser(roomID, userID)
}
func (a *cliAdapter) Broadcast(msg string) error                   { return a.srv.Broadcast(msg) }
func (a *cliAdapter) RoomSay(roomID string, msg string) error      { return a.srv.RoomSay(roomID, msg) }
func (a *cliAdapter) DisbandRoom(roomID string) error              { return a.srv.DisbandRoom(roomID) }
func (a *cliAdapter) SetMaxUsers(roomID string, n int) error       { return a.srv.SetMaxUsers(roomID, n) }
func (a *cliAdapter) SetReplayEnabled(enabled bool)                { a.srv.SetReplayEnabled(enabled) }
func (a *cliAdapter) SetRoomCreationEnabled(enabled bool)          { a.srv.SetRoomCreationEnabled(enabled) }
func (a *cliAdapter) IsReplayEnabled() bool                        { return a.srv.IsReplayEnabled() }
func (a *cliAdapter) IsRoomCreationEnabled() bool                  { return a.srv.IsRoomCreationEnabled() }
func (a *cliAdapter) SaveAdminData() error                         { return a.srv.SaveAdminData() }
func (a *cliAdapter) GetStats() map[string]interface{}             { return a.srv.GetStats() }
func (a *cliAdapter) Stop()                                        { a.srv.Stop() }

type pluginCLIAccess struct {
	srv *server.Server
}

func (p *pluginCLIAccess) PluginList() []string {
	pm := p.srv.PluginManager()
	if pm == nil {
		return nil
	}
	plugins := pm.GetPlugins()
	names := make([]string, len(plugins))
	for i, pl := range plugins {
		names[i] = pl.Config.Name + "@" + pl.Config.Version
		if pl.Process.IsRunning() && pl.Process.IsHealthy() {
			names[i] += " [OK]"
		} else if pl.Process.IsRunning() {
			names[i] += " [?]"
		} else {
			names[i] += " [X]"
		}
	}
	return names
}

func (p *pluginCLIAccess) PluginReload(name string) error {
	pm := p.srv.PluginManager()
	if pm == nil {
		return fmt.Errorf("插件系统未启用")
	}
	return pm.ReloadPlugin(name)
}

func (p *pluginCLIAccess) PluginUnload(name string) error {
	pm := p.srv.PluginManager()
	if pm == nil {
		return fmt.Errorf("插件系统未启用")
	}
	return pm.UnloadPlugin(name)
}

func (a *cliAdapter) PluginAccess() cli.PluginAccess {
	if a.srv.PluginManager() == nil {
		return nil
	}
	return &pluginCLIAccess{srv: a.srv}
}

func main() {
	configPath := flag.String("config", "server_config.yml", "配置文件路径")
	host := flag.String("host", "", "服务器监听地址（留空则使用配置文件）")
	port := flag.Int("port", 0, "服务器端口（0则使用配置文件）")
	noCli := flag.Bool("no-cli", false, "禁用交互式CLI")
	noPlugins := flag.Bool("no-plugins", false, "禁用插件系统")
	pluginDir := flag.String("plugin-dir", "", "插件目录（留空则使用配置文件）")
	flag.Parse()

	configPathResolved := server.GetConfigPath(*configPath)

	if abs, err := filepath.Abs(configPathResolved); err == nil {
		configPathResolved = abs
	}

	config, err := server.LoadConfig(configPathResolved)
	if err != nil {
		log.Printf("加载配置失败: %v, 使用默认配置", err)
		config = server.DefaultConfig()
	}

	if *host != "" {
		config.Host = *host
	}
	if *port != 0 {
		config.Port = *port
	}
	if *noPlugins {
		config.PluginsEnabled = false
	}
	if *pluginDir != "" {
		config.PluginDir = *pluginDir
		config.PluginsEnabled = true
	}

	if err := config.Validate(); err != nil {
		log.Fatalf("配置验证失败: %v", err)
	}

	log.Printf("%s v1.0 正在启动...", config.GetServerName())
	log.Printf("配置文件: %s", configPathResolved)

	srv := server.NewServer(config)

	configWatcher, err := server.NewConfigWatcher(configPathResolved, config)
	if err != nil {
		log.Printf("配置文件监听启动失败: %v (热重载不可用)", err)
	} else {
		log.Printf("配置文件热重载已启用")
		configWatcher.OnChange(func(oldCfg, newCfg server.ServerConfig) {
			srv.OnConfigChanged(oldCfg, newCfg)
		})
		defer configWatcher.Stop()
	}

	var cmdSystem *cli.CommandSystem
	if !*noCli {
		cmdSystem = cli.NewCommandSystem(&cliAdapter{srv: srv})
		cmdSystem.Start()
		defer cmdSystem.Stop()
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		var address string
		if config.Host == "" || config.Host == "0.0.0.0" {
			address = fmt.Sprintf("%s:%d", config.Host, config.Port)
		} else if config.Host == "::" {
			address = fmt.Sprintf("[::]:%d", config.Port)
		} else if len(config.Host) > 0 && config.Host[0] == ':' && config.Host != "::" {
			address = fmt.Sprintf("%s%d", config.Host, config.Port)
		} else {
			address = fmt.Sprintf("%s:%d", config.Host, config.Port)
		}

		if err := srv.Start(address); err != nil {
			log.Fatalf("服务器错误: %v", err)
		}
	}()

	<-sigChan
	log.Println("正在关闭服务器...")
	srv.Stop()
	log.Println("服务器已停止")
}