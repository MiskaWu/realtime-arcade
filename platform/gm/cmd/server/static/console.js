"use strict";
// GM 後台的主控台腳本：只有本機與預備環境的頁面載入它（正式環境的頁面沒有腳本，CSP 也不准）。這一版管登入與登出。
// - 金鑰只放進登入請求的本文，送出後清掉欄位；這支腳本不把它存在任何地方。
// - 權杖只放在這個分頁的 sessionStorage：關掉分頁就沒了，別的分頁拿不到。API 只認 Authorization 標頭（不認 cookie）。
// - 畫面上的字一律用 textContent 寫，伺服器回的名稱不會變成 HTML。角色與動作的名稱由頁面的 data-* 給（和權限表同一份）。
(() => {
  const root = document.getElementById("console");
  if (!root) {
    return;
  }
  const byId = (id) => document.getElementById(id);
  const apiBase = root.dataset.api;
  const roleNames = JSON.parse(root.dataset.roles || "{}");
  const actionNames = JSON.parse(root.dataset.actions || "{}");
  const form = byId("signin");
  const account = byId("account");
  const key = byId("key");
  const submit = form.querySelector('button[type="submit"]');
  const msg = byId("signin-msg");
  const signedIn = byId("signed-in");
  const headline = byId("headline");
  const signout = byId("signout");
  const title = byId("signin-title");
  const note = byId("signin-note");
  const store = "gm.session";
  // 格式和服務端一樣（platform/gm/internal/api/accounts.go）：帳號是小寫英數與連字號，金鑰是 32 位元組的 base64url（43 字元）。
  const accountPattern = /^[a-z0-9][a-z0-9-]{0,62}$/;
  const keyPattern = /^[A-Za-z0-9_-]{43}$/;
  const hints = {
    account: { el: byId("account-hint"), text: byId("account-hint").textContent, bad: "帳號是小寫英數與連字號，例如 ops-ming" },
    key: { el: byId("key-hint"), text: byId("key-hint").textContent, bad: "金鑰是 43 個字元（英數、- 與 _），請整段貼上" },
  };
  let expiryTimer = 0;

  const say = (text, tone) => {
    msg.textContent = text;
    msg.className = tone === "info" ? "msg info" : "msg";
    msg.hidden = text === "";
  };

  const mark = (name, input, ok) => {
    const h = hints[name];
    input.setAttribute("aria-invalid", ok ? "false" : "true");
    h.el.textContent = ok ? h.text : h.bad;
    h.el.className = ok ? "hint" : "hint bad";
  };

  const call = async (method, path, token, body) => {
    const headers = { Accept: "application/json" };
    if (token) {
      headers.Authorization = "Bearer " + token;
    }
    const init = { method, headers, cache: "no-store", credentials: "omit", referrerPolicy: "no-referrer" };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    const res = await fetch(apiBase + path, init);
    let data = null;
    if (res.status !== 204) {
      try {
        data = await res.json();
      } catch {
        data = null;
      }
    }
    return { status: res.status, data };
  };

  // 登入失敗一律同一句：帳號不存在、金鑰錯、帳號停用，服務端回的都是同一個 401，畫面也不分。
  const failText = (status) => {
    switch (status) {
      case 401:
        return "帳號或金鑰不對。";
      case 400:
        return "帳號或金鑰的格式不對。";
      case 404:
        return "這個環境沒有設定正式帳號，沒辦法登入。";
      case 429:
        return "嘗試太多次，請一分鐘後再試。";
      case 503:
        return "GM 服務暫時忙不過來，請稍後再試。";
      default:
        return "GM 服務出了問題（" + status + "），請稍後再試。";
    }
  };
  const offline = "連不上 GM 服務，請檢查網路後再試。";

  const saved = () => {
    try {
      const s = JSON.parse(sessionStorage.getItem(store) || "null");
      if (s && typeof s.token === "string" && Date.parse(s.expires_at) > Date.now()) {
        return s;
      }
    } catch {
      // 讀不到就當沒有登入
    }
    sessionStorage.removeItem(store);
    return null;
  };

  const taipei = (iso) =>
    new Date(iso).toLocaleString("zh-TW", {
      timeZone: "Asia/Taipei", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
    }) + "（台北）";

  const names = (codes, table) => (codes || []).map((c) => table[c] || c).join("、");

  const showForm = (text, tone) => {
    clearTimeout(expiryTimer);
    signedIn.hidden = true;
    form.hidden = false;
    title.textContent = "登入";
    note.hidden = false;
    headline.textContent = "用帳號與金鑰登入";
    say(text, tone);
  };

  const showSignedIn = (session, me) => {
    form.hidden = true;
    say("");
    byId("who-name").textContent = me.name || me.id;
    byId("who-id").textContent = me.id;
    byId("who-roles").textContent = names(me.roles, roleNames);
    byId("who-until").textContent = taipei(session.expires_at);
    byId("who-can").textContent = names(me.allowed, actionNames) || "沒有任何動作";
    headline.textContent = "已登入：" + (me.name || me.id);
    title.textContent = "目前登入";
    note.hidden = true;
    signedIn.hidden = false;
    clearTimeout(expiryTimer);
    expiryTimer = setTimeout(() => {
      sessionStorage.removeItem(store);
      showForm("登入已過期，請重新登入。", "info");
    }, Math.max(0, Date.parse(session.expires_at) - Date.now()));
  };

  const setBusy = (busy) => {
    submit.disabled = busy;
    submit.textContent = busy ? "登入中…" : "登入";
  };

  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const id = account.value.trim();
    const k = key.value.replace(/\s+/g, ""); // 貼上時常多帶空白或換行；金鑰本身沒有空白
    const okAccount = accountPattern.test(id);
    const okKey = keyPattern.test(k);
    mark("account", account, okAccount);
    mark("key", key, okKey);
    if (!okAccount || !okKey) {
      say("");
      (okAccount ? key : account).focus();
      return;
    }
    setBusy(true);
    say("");
    try {
      const { status, data } = await call("POST", "sessions", "", { account: id, key: k });
      if (status === 201 && data && data.token) {
        key.value = "";
        const session = { token: data.token, expires_at: data.expires_at };
        sessionStorage.setItem(store, JSON.stringify(session));
        showSignedIn(session, data.me);
        signout.focus();
        return;
      }
      if (status === 401) {
        key.value = "";
        key.focus();
      }
      say(failText(status));
    } catch {
      say(offline);
    } finally {
      setBusy(false);
    }
  });

  signout.addEventListener("click", async () => {
    const s = saved();
    sessionStorage.removeItem(store);
    if (s) {
      try {
        await call("DELETE", "session", s.token);
      } catch {
        // 連不上也照樣在這一頁登出；權杖到期就失效
      }
    }
    showForm("已登出。", "info");
    account.focus();
  });

  const start = async () => {
    try {
      const { status, data } = await call("GET", "info", "");
      if (status === 200 && data && !data.sign_in) {
        for (const el of form.elements) {
          el.disabled = true;
        }
        showForm(failText(404), "info");
        return;
      }
    } catch {
      showForm(offline);
      return;
    }
    const s = saved();
    if (!s) {
      return;
    }
    try {
      const { status, data } = await call("GET", "me", s.token);
      if (status === 200 && data) {
        showSignedIn(s, data);
        return;
      }
      if (status === 401) {
        sessionStorage.removeItem(store);
        showForm("登入已過期，請重新登入。", "info");
        return;
      }
      showForm(failText(status));
    } catch {
      showForm(offline);
    }
  };

  start();
})();
