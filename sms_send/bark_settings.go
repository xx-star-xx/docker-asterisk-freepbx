package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/gin-gonic/gin"
)

type BarkSettings struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
}

var barkSettingsMu sync.Mutex

func barkSettingsPath() string {
	root := os.Getenv("EC20_DATA_DIR")
	if root == "" {
		root = "/data"
	}
	return filepath.Join(root, "config", "bark.json")
}

func loadBarkSettings() (BarkSettings, error) {
	barkSettingsMu.Lock()
	defer barkSettingsMu.Unlock()
	var settings BarkSettings
	b, err := os.ReadFile(barkSettingsPath())
	if os.IsNotExist(err) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	err = json.Unmarshal(b, &settings)
	return settings, err
}

func getBarkSettings(c *gin.Context) {
	s, err := loadBarkSettings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, APIResponse{Success: false, Message: "无法读取通知设置"})
		return
	}
	// Never return the saved device key to the browser.
	c.JSON(http.StatusOK, APIResponse{Success: true, Data: gin.H{"enabled": s.Enabled, "configured": s.URL != ""}})
}

func putBarkSettings(c *gin.Context) {
	var settings BarkSettings
	if c.ShouldBindJSON(&settings) != nil {
		c.JSON(http.StatusBadRequest, APIResponse{Success: false, Message: "无效的设置"})
		return
	}
	old, err := loadBarkSettings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, APIResponse{Success: false})
		return
	}
	if settings.URL == "" {
		settings.URL = old.URL
	}
	if settings.Enabled || settings.URL != "" {
		u, err := url.Parse(settings.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" || u.Path == "/" {
			c.JSON(http.StatusBadRequest, APIResponse{Success: false, Message: "请填写 Bark 中以 https:// 开头、包含设备 Key 的推送地址"})
			return
		}
	}
	b, err := json.Marshal(settings)
	if err != nil {
		c.JSON(http.StatusInternalServerError, APIResponse{Success: false})
		return
	}
	barkSettingsMu.Lock()
	defer barkSettingsMu.Unlock()
	path := barkSettingsPath()
	if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
		var f *os.File
		f, err = os.CreateTemp(filepath.Dir(path), ".bark-*")
		if err == nil {
			defer os.Remove(f.Name())
			if err = f.Chmod(0600); err == nil {
				_, err = f.Write(b)
			}
			if err == nil {
				err = f.Sync()
			}
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Rename(f.Name(), path)
			}
		}
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, APIResponse{Success: false, Message: "保存失败"})
		return
	}
	c.JSON(http.StatusOK, APIResponse{Success: true, Message: "Bark 设置已保存"})
}
