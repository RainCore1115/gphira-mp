package plugin

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"
)

type PluginProcess struct {
	Name    string
	Version string

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	stderr  io.ReadCloser
	reader  *MessageReader
	writer  *MessageWriter

	mu           sync.Mutex
	running      bool
	healthy      bool
	subscriptions []EventType

	healthTicker  *time.Ticker
	lastHeartbeat time.Time

	onStop func()
}

func NewPluginProcess(name, execPath string, args ...string) *PluginProcess {
	return &PluginProcess{
		Name:    name,
		running: false,
		healthy: false,
		subscriptions: make([]EventType, 0),
	}
}

func (p *PluginProcess) SetCommand(cmd *exec.Cmd) {
	p.cmd = cmd
}

func (p *PluginProcess) Start() error {
	if p.cmd == nil {
		return fmt.Errorf("未设置命令")
	}

	stdin, err := p.cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("创建stdin管道失败: %w", err)
	}
	stdout, err := p.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("创建stdout管道失败: %w", err)
	}
	stderr, err := p.cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("创建stderr管道失败: %w", err)
	}

	p.stdin = stdin
	p.stdout = stdout
	p.stderr = stderr
	p.reader = NewMessageReader(bufio.NewReader(stdout))
	p.writer = NewMessageWriter(stdin)

	if err := p.cmd.Start(); err != nil {
		return fmt.Errorf("启动插件进程失败: %w", err)
	}

	p.running = true
	p.lastHeartbeat = time.Now()

	go p.monitorStderr()
	go p.healthCheckLoop()

	return nil
}

func (p *PluginProcess) monitorStderr() {
	scanner := bufio.NewScanner(p.stderr)
	for scanner.Scan() {
		log.Printf("[Plugin:%s] %s", p.Name, scanner.Text())
	}
}

func (p *PluginProcess) healthCheckLoop() {
	p.healthTicker = time.NewTicker(PluginHeartbeatInterval)
	defer p.healthTicker.Stop()

	for range p.healthTicker.C {
		p.mu.Lock()
		if !p.running {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		p.mu.Lock()
		p.healthy = false
		p.mu.Unlock()

		resp, err := p.SendEvent(&EventData{Type: "heartbeat"})
		if err == nil && resp != nil {
			p.mu.Lock()
			p.healthy = true
			p.lastHeartbeat = time.Now()
			p.mu.Unlock()
		}
	}
}

func (p *PluginProcess) SendEvent(event *EventData) (*PluginResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.running {
		return nil, fmt.Errorf("插件未运行")
	}

	if err := p.writer.WriteEvent(event); err != nil {
		return nil, fmt.Errorf("发送事件失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), PluginResponseTimeout)
	defer cancel()

	respCh := make(chan *PluginResponse, 1)
	errCh := make(chan error, 1)

	go func() {
		var resp PluginResponse
		if err := p.reader.decoder.Decode(&resp); err != nil {
			errCh <- fmt.Errorf("读取响应失败: %w", err)
			return
		}
		respCh <- &resp
	}()

	select {
	case resp := <-respCh:
		return resp, nil
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, fmt.Errorf("插件响应超时 (%v)", PluginResponseTimeout)
	}
}

func (p *PluginProcess) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

func (p *PluginProcess) IsHealthy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.healthy && time.Since(p.lastHeartbeat) < PluginHeartbeatInterval*3
}

func (p *PluginProcess) Stop() error {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return nil
	}
	p.running = false
	p.healthy = false

	if p.healthTicker != nil {
		p.healthTicker.Stop()
	}
	p.mu.Unlock()

	if p.stdin != nil {
		p.stdin.Close()
	}

	done := make(chan struct{})
	go func() {
		if p.cmd != nil && p.cmd.Process != nil {
			p.cmd.Process.Wait()
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if p.cmd != nil && p.cmd.Process != nil {
			p.cmd.Process.Kill()
		}
	}

	if p.onStop != nil {
		p.onStop()
	}

	return nil
}

func (p *PluginProcess) GetSubscriptions() []EventType {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := make([]EventType, len(p.subscriptions))
	copy(result, p.subscriptions)
	return result
}

func (p *PluginProcess) SetSubscriptions(subs []EventType) {
	p.mu.Lock()
	p.subscriptions = subs
	p.mu.Unlock()
}

func (p *PluginProcess) SetOnStop(fn func()) {
	p.mu.Lock()
	p.onStop = fn
	p.mu.Unlock()
}

// ────────────────────────────────────────
// Plugin boot helpers — used by plugin authors
// ────────────────────────────────────────

type PluginBoot struct {
	reader *MessageReader
	writer *MessageWriter

	name    string
	version string
	handler func(*EventData) *PluginResponse

	running bool
}

func NewPluginBoot(name, version string, handler func(*EventData) *PluginResponse) *PluginBoot {
	return &PluginBoot{
		name:    name,
		version: version,
		handler: handler,
	}
}

func (b *PluginBoot) Run() error {
	b.reader = NewMessageReader(os.Stdin)
	b.writer = NewMessageWriter(os.Stdout)

	subs := b.determineSubscriptions()
	req := &RegisterRequest{
		Type:          EventPluginRegister,
		PluginName:    b.name,
		PluginVersion: b.version,
		Subscriptions: subs,
	}

	if err := b.writer.WriteRegisterRequest(req); err != nil {
		return fmt.Errorf("注册请求发送失败: %w", err)
	}

	var regResp RegisterResponse
	if err := b.reader.decoder.Decode(&regResp); err != nil {
		return fmt.Errorf("读取注册响应失败: %w", err)
	}

	if !regResp.Success {
		errMsg := "注册被拒绝"
		if regResp.Error != nil {
			errMsg = *regResp.Error
		}
		return fmt.Errorf("注册失败: %s", errMsg)
	}

	b.running = true
	for b.running {
		event, err := b.reader.ReadEvent()
		if err != nil {
			if b.running {
				return fmt.Errorf("读取事件失败: %w", err)
			}
			return nil
		}

		if event.Type == "heartbeat" {
			b.writer.WriteResponse(&PluginResponse{Allow: true})
			continue
		}

		resp := b.handler(event)
		if resp == nil {
			resp = &PluginResponse{Allow: true, EventType: event.Type}
		}
		if err := b.writer.WriteResponse(resp); err != nil {
			return fmt.Errorf("发送响应失败: %w", err)
		}
	}

	return nil
}

func (b *PluginBoot) determineSubscriptions() []EventType {
	subs := []EventType{
		EventPlayerPreAuthenticate, EventPlayerPostLogin,
		EventPlayerDisconnect, EventPlayerSessionTimeout,
		EventRoomPreCreate, EventRoomPostCreate,
		EventRoomDestroy, EventRoomHostChange,
		EventRoomLockChange, EventRoomCycleChange,
		EventRoomPreSelectChart, EventRoomPostSelectChart,
		EventPlayerPreJoinRoom, EventPlayerPostJoinRoom,
		EventPlayerLeaveRoom,
		EventGameRequireStart, EventGameStart, EventGamePlayingStart,
		EventGameEnd, EventGameAbort,
		EventPlayerReady, EventPlayerCancelReady, EventPlayerPlayed,
		EventRoomChat,
		EventServerStart, EventServerStop, EventConfigChanged,
	}
	return subs
}

func (b *PluginBoot) Stop() {
	b.running = false
	os.Exit(0)
}