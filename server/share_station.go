package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	ShareStationUploadEndpoint = "/api/replay/upload"
	ShareStationUploadTimeout  = 30 * time.Second
)

type ShareStationUploader struct {
	config     ServerConfig
	httpClient *http.Client
}

func NewShareStationUploader(config ServerConfig) *ShareStationUploader {
	client := &http.Client{
		Timeout: ShareStationUploadTimeout,
	}

	if config.OutboundProxy != "" {
		client.Transport = &http.Transport{
			Proxy: http.ProxyFromEnvironment,
		}
	}

	return &ShareStationUploader{
		config:     config,
		httpClient: client,
	}
}

type ShareStationUploadRequest struct {
	Token    string `json:"token"`
	ChartID  int32  `json:"chartId"`
	UserID   int32  `json:"userId"`
	Score    int32  `json:"score"`
	Perfect  int32  `json:"perfect"`
	Good     int32  `json:"good"`
	Bad      int32  `json:"bad"`
	Miss     int32  `json:"miss"`
	MaxCombo int32  `json:"maxCombo"`
	Accuracy float32 `json:"accuracy"`
	FullCombo bool   `json:"fullCombo"`
	Std      float32 `json:"std"`
	StdScore float32 `json:"stdScore"`
	File     []byte  `json:"file"`
}

type ShareStationUploadResponse struct {
	OK  bool   `json:"ok"`
	URL string `json:"url"`
}

func (s *ShareStationUploader) UploadReplay(filePath string, userID int32, chartID int32, record Record) (string, error) {
	if s.config.ShareStationToken == "" {
		return "", fmt.Errorf("未配置 ShareStation token")
	}

	fileData, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("读取回放文件失败: %w", err)
	}

	req := ShareStationUploadRequest{
		Token:     s.config.ShareStationToken,
		ChartID:   chartID,
		UserID:    userID,
		Score:     record.Score,
		Perfect:   record.Perfect,
		Good:      record.Good,
		Bad:       record.Bad,
		Miss:      record.Miss,
		MaxCombo:  record.MaxCombo,
		Accuracy:  record.Accuracy,
		FullCombo: record.FullCombo,
		Std:       record.Std,
		StdScore:  record.StdScore,
		File:      fileData,
	}

	body, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("序列化请求失败: %w", err)
	}

	apiURL := s.config.ShareStationAPI + ShareStationUploadEndpoint
	httpReq, err := http.NewRequest("POST", apiURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("上传请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("上传失败: HTTP %d - %s", resp.StatusCode, string(respBody))
	}

	var uploadResp ShareStationUploadResponse
	if err := json.Unmarshal(respBody, &uploadResp); err != nil {
		return "", fmt.Errorf("解析响应失败: %w", err)
	}

	if !uploadResp.OK {
		return "", fmt.Errorf("上传失败: 服务器拒绝")
	}

	return uploadResp.URL, nil
}

func (s *ShareStationUploader) CleanupOldReplays(baseDir string, keepDays int) (int, error) {
	if keepDays <= 0 {
		keepDays = 4
	}
	cutoff := time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour)
	deleted := 0

	err := filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".phirarec" {
			return nil
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(path); err == nil {
				deleted++
			}
		}
		return nil
	})

	return deleted, err
}