package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// 兩種模式的頁面（驗收 g-gm-split-modes SM6）：伺服器照模式只放這一份收的登入。
// 只正式：最上面一顆連到示範那一份的「用示範身分進入」、不列示範人物，帳號＋金鑰的表單直接展開；
// 只示範：只有示範人物，沒有帳號＋金鑰那一段，說明不提「已接上遊戲的真帳」。頁首的環境字樣照模式寫。
func TestModePages(t *testing.T) {
	demoLink := `<a class="btn secondary" id="demo-link" href="` + api.ModeDemo.Base() + `">用示範身分進入</a>`
	official := []string{demoLink, `<section class="formal" id="signin-more" aria-labelledby="signin-title">`, `<form id="signin" method="post" novalidate>`, `<p class="headline" id="headline">用帳號與金鑰登入</p>`}
	notOfficial := []string{`id="personas"`, `id="demo-msg"`, `<template id="tpl-persona">`, `<details class="more" id="signin-more"`, "不能動已接上遊戲的真帳"}
	demo := []string{`<div class="personas" id="personas"></div>`, `<template id="tpl-persona">`, `<p class="headline" id="headline">選一位示範身分進入</p>`, "這是共用示範資料，請不要填真實個資"}
	notDemo := []string{`<form id="signin"`, "用帳號與金鑰登入", `id="signin-more"`, "不能動已接上遊戲的真帳", `id="demo-link"`}
	for _, c := range []struct {
		kv       map[string]string
		path     string // 這一份的前綴（驗收 b-gm-demo-service DS3）
		banner   string
		has, not []string
	}{
		{map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "official"}, "/gm/", "預備環境", official, notOfficial},
		{map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "official"}, "/gm/", "正式站", official, notOfficial},
		{map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "demo"}, "/gm-demo/", "預備環境・示範：資料是示範用，不會動到玩家帳", demo, notDemo},
		{map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "demo"}, "/gm-demo/", "示範站：資料是示範用，不會動到玩家帳", demo, notDemo},
	} {
		s, err := newService(t.Context(), slog.Default(), GM(), lookupOf(c.kv))
		if err != nil {
			t.Fatalf("%v：%v", c.kv, err)
		}
		code, _, body := do(t, s.handler, http.MethodGet, c.path)
		if code != http.StatusOK {
			t.Fatalf("%v：頁面 %d", c.kv, code)
		}
		if !strings.Contains(body, `<p class="env" id="env">`+c.banner+`</p>`) {
			t.Errorf("%v：頁首要寫「%s」", c.kv, c.banner)
		}
		for _, want := range c.has {
			if !strings.Contains(body, want) {
				t.Errorf("%v：頁面少了 %s", c.kv, want)
			}
		}
		for _, bad := range c.not {
			if strings.Contains(body, bad) {
				t.Errorf("%v：頁面不該有 %s", c.kv, bad)
			}
		}
	}
	// 只正式的「用示範身分進入」在帳號＋金鑰之前（ADR-0007 第 4 題：舊連結打開是登入頁，最上面一顆帶到示範）
	s, err := newService(t.Context(), slog.Default(), GM(), lookupOf(map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "official"}))
	if err != nil {
		t.Fatal(err)
	}
	_, _, body := do(t, s.handler, http.MethodGet, "/gm/")
	if i, j := strings.Index(body, demoLink), strings.Index(body, `<form id="signin"`); i < 0 || j < i {
		t.Errorf("「用示範身分進入」要在帳號＋金鑰的表單之前（%d、%d）", i, j)
	}
}

// 每一種環境與模式都有頁首的標示（新增時要補，否則服務起不來）。
func TestEveryModeHasBanner(t *testing.T) {
	for _, env := range []api.Env{api.EnvNext, api.EnvProd} {
		for _, mode := range []api.Mode{api.ModeBoth, api.ModeOfficial, api.ModeDemo} {
			if _, err := renderPage(env, mode); err != nil {
				t.Errorf("%s・%q：%v", env, mode, err)
			}
		}
	}
	if _, err := renderPage(api.EnvNext, "combined"); !errors.Is(err, errNoEnvLabel) {
		t.Errorf("不認得的模式：要 errNoEnvLabel，得到 %v", err)
	}
}

// 只示範帶正式帳號或稽核紀錄的資料夾就起不來（SM2），在服務的進入點也一樣。
func TestDemoModeRefusesSecrets(t *testing.T) {
	for _, kv := range []map[string]string{
		{"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_GM_ACCOUNTS": "/run/secrets/accounts"},
		{"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_STATE_DIR": t.TempDir()},
		{"MR_GM_MODE": "combined"},
	} {
		if _, err := newService(t.Context(), slog.Default(), GM(), lookupOf(kv)); err == nil {
			t.Errorf("%v：要起不來", kv)
		}
	}
}
