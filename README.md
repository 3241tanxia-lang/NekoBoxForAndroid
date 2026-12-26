# NekoBox Modify

這是 [MatsuriDayo/NekoBoxForAndroid](https://github.com/MatsuriDayo/NekoBoxForAndroid) 的社群延續專案。原倉庫已於 2026-11-21 歸檔，最後正式版為 1.4.2（sing-box 1.12.19-neko-1）。

本倉庫在 GPL-3.0 下繼續維護，並整合既有開源延續工作中已完成的核心適配：

- 主內核：sing-box **1.14.10**（目前穩定線為 1.14.11；此樹保留 Android / DNS / Clash API 適配補丁）
- 可切換內核：mihomo **1.19.34**
- 節點策略組：手動選擇、最低延遲、故障轉移、負載均衡
- 完整分流預設：廣告攔截、區域直連、常見境外服務代理

本專案與 MatsuriDayo、SagerNet/sing-box、MetaCubeX/mihomo 無官方關聯。

## 下載

到本倉庫的 [Releases](../../releases) 或 GitHub Actions 產物下載 APK。一般手機選 `arm64-v8a`。

請不要使用 2024 年 5 月之後由第三方控制的 Google Play「NekoBox」版本。

## 使用

1. 匯入訂閱或手動新增節點。
2. 在分組設定中打開選擇器，並選擇策略：手動 / 最低延遲 / 故障轉移 / 負載均衡。
3. 在設定中選擇內核：`sing-box` 或 `mihomo`。
4. 首次啟動會寫入完整分流規則；也可在路由頁選單重新套用。

## 授權

GPL-3.0-or-later。上游歸屬見 `NOTICE`、`LICENSE`，以及 `NekoBox/`、`sing-box/`、`mihomo/` 內的授權文件。

## 建置

GitHub Actions 會編譯 `libcore` 並產出 APK。本機建置需要 Go 1.26、JDK 21、Android SDK 與 NDK 27。
