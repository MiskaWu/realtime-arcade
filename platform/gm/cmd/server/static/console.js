"use strict";
// GM 後台的主控台腳本：每個環境的頁面都載入它。
// 管登入（示範身分一鍵進入、帳號＋金鑰）、示範身分之間換人與登出，以及登入後的工作台：查玩家、查局紀錄、調整積分（右側抽屜）、
// 待決申請的核准與駁回、稽核紀錄。
// - 金鑰只放進登入請求的本文，送出後清掉欄位；這支腳本不把它存在任何地方。
// - 權杖只放在這個分頁的 sessionStorage：關掉分頁就沒了，別的分頁拿不到。API 只認 Authorization 標頭（不認 cookie）。
// - 畫面上的字一律用 textContent 寫，重複的列從頁面的 <template> 複製；伺服器回的名稱與原因不會變成 HTML。
// - 角色、角色能做什麼、動作、結果、申請事件、拒絕原因、申請狀態的名稱由頁面的 data-* 給，這裡不另抄。
// - 寫入的指令編號由這裡產生；結果不明時保留編號、鎖住內容，重送用同一個編號，服務保證不會做兩次。
// - 門檻、單筆上限、時間範圍、申請的有效期限、查局紀錄的上限都取自 GET /v1/me 的 limits；畫面上的預估只是提示，結果以服務回的為準。
(() => {
  const root = document.getElementById("console");
  if (!root) {
    return;
  }
  const byId = (id) => document.getElementById(id);
  const parse = (s) => {
    try {
      return JSON.parse(s || "{}");
    } catch {
      return {};
    }
  };
  const names = {
    role: parse(root.dataset.roles),
    roleNote: parse(root.dataset.roleNotes),
    action: parse(root.dataset.actions),
    outcome: parse(root.dataset.outcomes),
    event: parse(root.dataset.events),
    code: parse(root.dataset.codes),
    state: parse(root.dataset.states),
  };
  const label = (table, code) => (code && table[code]) || code || "";
  const apiBase = root.dataset.api;
  const store = "gm.session";
  const maxText = 500; // 原因與備註的上限（位元組），和服務的 gm.MaxText 相同

  // ---- 共用的小工具 ----
  const num = (n) => Math.abs(n).toLocaleString("en-US");
  const plain = (n) => n.toLocaleString("en-US");
  const signed = (n) => (n > 0 ? "+" : n < 0 ? "−" : "") + num(n);
  const taipei = (iso) =>
    new Date(iso).toLocaleString("zh-TW", {
      timeZone: "Asia/Taipei", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
    });
  const span = (sec) => (sec % 3600 === 0 ? sec / 3600 + " 小時" : sec % 60 === 0 ? sec / 60 + " 分鐘" : sec + " 秒");
  const bytes = (s) => new TextEncoder().encode(s).length;
  const invisible = /[\p{Cc}\p{Cf}]/u; // 服務不收控制字元與格式字元（例如反轉文字方向）
  // shortId 是申請編號給人看的短寫：編號是「帳號:畫面產生的 32 個十六進位字」，只顯示後半的前 8 個字，完整的放在 title。
  const shortId = (id) => {
    const s = id.slice(id.lastIndexOf(":") + 1);
    return s.length > 8 ? s.slice(0, 8) : s;
  };
  const putId = (el, f, id, prefix) => {
    const node = part(el, f);
    node.textContent = (prefix || "") + shortId(id);
    node.title = id;
  };
  const newId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
  const clone = (id) => byId(id).content.firstElementChild.cloneNode(true);
  const part = (el, f) => el.querySelector('[data-f="' + f + '"]');
  const put = (el, f, text) => {
    part(el, f).textContent = text;
  };
  // 樣式名只用寫死的字串（測試守著）：伺服器給的值不當樣式名，避免和版面的樣式撞名。
  const tint = (el, n) => {
    el.classList.toggle("pos", n > 0);
    el.classList.toggle("neg", n < 0);
  };
  // note 在訊息列寫一句：tone 空的是錯誤（紅），info 是說明，ok 是完成。
  const note = (el, text, tone) => {
    el.textContent = text;
    el.className = "msg";
    el.classList.toggle("info", tone === "info");
    el.classList.toggle("ok", tone === "ok");
    el.hidden = text === "";
  };
  const mark = (hint, input, bad, text) => {
    input.setAttribute("aria-invalid", bad ? "true" : "false");
    hint.textContent = bad || text;
    hint.className = bad ? "hint bad" : "hint";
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

  const offline = "連不上 GM 服務，請檢查網路後再試。";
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
  // 示範身分進不去：沒有密碼可錯，只剩限流、服務忙與其他錯誤。
  const demoFail = (status) => (status === 401 || status === 400 || status === 404 ? failText(503) : failText(status));
  const readFail = (status) => {
    switch (status) {
      case 403:
        return "你的帳號不能看這一項。";
      case 429:
        return "操作太頻繁，請一分鐘後再試。";
      default:
        return "GM 服務暫時讀不到資料（" + status + "），請稍後再試。";
    }
  };
  // movedHint 是遊戲換了位子或重開過：這一筆有沒有生效不知道，重送也不會好，要核准人查帳結案（自己是核准人時要另一位）。
  const movedHint = () =>
    "遊戲換了位子或重開過，重送也完成不了；這筆有沒有生效要查遊戲那邊的帳，請" +
    (can("command.closeout") ? "另一位核准人" : "核准人") +
    "在「待決申請」的「卡住的調整」查帳結案。";
  // 寫入沒有留下結果的錯誤（結果不明的另外處理）。
  const writeFail = (status, data) => {
    switch (status) {
      case 503:
        if (data && data.code === "store_full") {
          return me && me.demo
            ? "示範資料存滿了，這次沒有生效；要等下一次部署清空才能再寫，查詢照常可以用。"
            : "稽核紀錄存滿了，這次沒有生效；要請管部署的人換新檔才能再寫，查餘額與申請照常可以用。";
        }
        return "這個環境關閉了寫入，沒有生效。";
      case 429:
        return "操作太頻繁，請一分鐘後再試。";
      case 400:
      case 413:
        return "內容不合規定（例如原因有看不見的字元或太長），沒有生效。";
      case 409:
        if (data && data.code === "target_changed") {
          return movedHint();
        }
        return "這個指令編號已經用在別的內容，沒有生效；請再送一次。";
      case 403:
        return "你的帳號不能做這件事。";
      default:
        return "GM 服務出了問題（" + status + (data && data.code ? "，" + data.code : "") + "），沒有生效。";
    }
  };
  // unknown 是結果不明：連不上，或服務回「用同一個編號重送」。這時不知道有沒有生效，要保留編號重送。
  const unknown = (r) => !r || (r.status === 503 && r.data && r.data.retry_same_id === true);

  // ---- 狀態 ----
  let session = null; // { token, expires_at, demo }：demo 是示範身分的權杖，重新整理後權杖失效時靠它決定回到哪一段
  let me = null; // GET /v1/me
  let games = []; // GET /v1/info 的 games
  // gameOf 查一款遊戲；不在清單上的當成沒接上。定義在用到它的函式之前，載入時就呼叫也不會踩到還沒初始化的常數。
  const gameOf = (id) => games.find((g) => g.id === id) || { connected: false };
  let personas = []; // GET /v1/demo/personas
  // 上限由服務給（GET /v1/me 的 limits）。少了任何一項、或不是該有的整數時，頁面不知道該擋多少：
  // limitsOk 為 false，金額一律擋下並寫明原因，不拿缺的欄位去比大小（undefined 比什麼都是 false，等於放行）。
  const noLimits = { adjust_threshold: 0, adjust_limit: 0, adjust_window_seconds: 0, request_ttl_seconds: 0 };
  const noLimitsText = "GM 服務沒有給調整的上限，現在不能調整；請重新整理頁面，還是這樣請找管理者。";
  let limits = noLimits;
  let limitsOk = false;
  const readLimits = (l) => {
    const whole = (v, min) => Number.isSafeInteger(v) && v >= min;
    limitsOk = !!l && whole(l.adjust_threshold, 0) && whole(l.adjust_limit, 1) && whole(l.adjust_window_seconds, 1) && whole(l.request_ttl_seconds, 1);
    limits = limitsOk ? l : noLimits;
  };
  let expiryTimer = 0;
  let pollTimer = 0;
  const can = (action) => !!me && (me.allowed || []).includes(action);
  const gameName = (id) => (games.find((g) => g.id === id) || { name: id }).name;

  // ---- 登入與登出 ----
  const intro = byId("intro");
  const signinArea = byId("signin-area");
  const bench = byId("bench");
  const form = byId("signin");
  const account = byId("account");
  const key = byId("key");
  const submit = form ? form.querySelector('button[type="submit"]') : null;
  const msg = byId("signin-msg");
  const headline = byId("headline");
  const signout = byId("signout");
  const signinMore = byId("signin-more");
  const personaBox = byId("personas");
  const demoMsg = byId("demo-msg");
  const switchBox = byId("switch");
  const switchList = byId("switch-list");
  // 這一份收哪幾種登入：伺服器照模式只放收的那幾段（驗收 g-gm-split-modes SM6），頁面上沒有的那一段這裡也不接線。
  const hasForm = form !== null;
  const hasDemo = personaBox !== null;
  // toForm 是登入頁的說明寫在帳號＋金鑰那一段：只有一段時一律寫在那一段，兩段都在時看剛才登入的是不是正式帳號。
  const toForm = (formal) => hasForm && (!!formal || !hasDemo);
  // entryHeadline 是登入頁的標題：伺服器照模式給，只正式又還沒有正式帳號時開頁後換掉。
  let entryHeadline = headline.textContent;
  // focusEntry 把焦點放回登入頁：正式帳號回到帳號欄，示範身分回到第一位示範身分（還沒載入時放在帳號欄）。
  const focusEntry = (formal) => {
    const el = toForm(formal) ? account : personaBox.querySelector("button") || account;
    if (el) {
      el.focus();
    }
  };
  // 格式和服務端一樣（platform/gm/internal/api/accounts.go）：帳號是小寫英數與連字號，金鑰是 32 位元組的 base64url（43 字元）。
  const accountPattern = /^[a-z0-9][a-z0-9-]{0,62}$/;
  const keyPattern = /^[A-Za-z0-9_-]{43}$/;
  const hint = (id, bad) => {
    const el = byId(id);
    return { el, text: el ? el.textContent : "", bad };
  };
  const hints = {
    account: hint("account-hint", "帳號是小寫英數與連字號，例如 ops-ming"),
    key: hint("key-hint", "金鑰是 43 個字元（英數、- 與 _），請整段貼上"),
  };
  const markSignIn = (name, input, ok) => mark(hints[name].el, input, ok ? "" : hints[name].bad, hints[name].text);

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

  const stopTimers = () => {
    clearTimeout(expiryTimer);
    clearInterval(pollTimer);
  };

  // showSignIn 回到登入頁。formal 是剛才登入的是正式帳號：說明寫在帳號＋金鑰的表單裡、表單打開；其他時候寫在示範身分那一段。
  const showSignIn = (text, tone, formal) => {
    stopTimers();
    if (drawer.open) {
      drawer.close();
    }
    resetWork();
    bench.hidden = true;
    intro.hidden = false;
    signinArea.hidden = false;
    headline.textContent = entryHeadline;
    const there = toForm(formal);
    if (hasForm) {
      note(msg, there ? text || "" : "", tone);
    }
    if (hasDemo) {
      note(demoMsg, there ? "" : text || "", tone);
    }
    if (there && signinMore instanceof HTMLDetailsElement) {
      signinMore.open = true;
    }
  };

  // expire 是登入在操作途中失效（服務回 401 或到期）：回到登入表單並說明，填到一半的內容不留。
  const expire = () => {
    // 還沒進工作台（重新整理時權杖已失效）就看存下的權杖是不是示範身分的
    const formal = me ? !me.demo : !(session && session.demo);
    sessionStorage.removeItem(store);
    session = null;
    me = null;
    showSignIn("登入已過期，請重新登入。", "info", formal);
    focusEntry(formal);
  };

  // send 是登入後的請求：帶權杖，服務回 401 時回到登入表單。連不上時丟出例外，由呼叫端處理。
  const send = async (method, path, body) => {
    const r = await call(method, path, session ? session.token : "", body);
    if (r.status === 401) {
      expire();
    }
    return r;
  };

  const setSigningIn = (busy) => {
    submit.disabled = busy;
    submit.textContent = busy ? "登入中…" : "登入";
  };

  // 只示範的一份沒有帳號＋金鑰的表單
  form?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const id = account.value.trim();
    const k = key.value.replace(/\s+/g, ""); // 貼上時常多帶空白或換行；金鑰本身沒有空白
    const okAccount = accountPattern.test(id);
    const okKey = keyPattern.test(k);
    markSignIn("account", account, okAccount);
    markSignIn("key", key, okKey);
    if (!okAccount || !okKey) {
      note(msg, "");
      (okAccount ? key : account).focus();
      return;
    }
    setSigningIn(true);
    note(msg, "");
    try {
      const { status, data } = await call("POST", "sessions", "", { account: id, key: k });
      if (status === 201 && data && data.token) {
        key.value = "";
        session = { token: data.token, expires_at: data.expires_at };
        sessionStorage.setItem(store, JSON.stringify(session));
        enterBench(data.me);
        return;
      }
      if (status === 401) {
        key.value = "";
        key.focus();
      }
      note(msg, failText(status));
    } catch {
      note(msg, offline);
    } finally {
      setSigningIn(false);
    }
  });

  signout.addEventListener("click", async () => {
    const s = session;
    const formal = !!me && !me.demo;
    sessionStorage.removeItem(store);
    session = null;
    me = null;
    showSignIn("已登出。", "info", formal);
    focusEntry(formal);
    if (s) {
      try {
        await call("DELETE", "session", s.token);
      } catch {
        // 連不上也照樣在這一頁登出；權杖到期就失效
      }
    }
  });

  // ---- 示範身分：一鍵進入、頂列換人 ----
  // begin 存下新的權杖並進工作台；prefer 是換人時原本在看的檢視。
  const begin = (data, prefer) => {
    session = { token: data.token, expires_at: data.expires_at, demo: true };
    sessionStorage.setItem(store, JSON.stringify(session));
    enterBench(data.me, prefer);
  };

  const renderPersonas = () => {
    personaBox.textContent = "";
    for (const p of personas) {
      const b = clone("tpl-persona");
      put(b, "name", p.name);
      put(b, "role", label(names.role, p.role));
      put(b, "note", label(names.roleNote, p.role));
      b.addEventListener("click", () => demoSignIn(p, b));
      personaBox.append(b);
    }
  };

  const demoSignIn = async (p, btn) => {
    const all = Array.from(personaBox.querySelectorAll("button"));
    for (const b of all) {
      b.disabled = true;
    }
    btn.setAttribute("aria-busy", "true");
    note(demoMsg, "");
    try {
      const { status, data } = await call("POST", "demo/sessions", "", { persona: p.persona });
      if (status === 201 && data && data.token) {
        begin(data);
        return;
      }
      note(demoMsg, demoFail(status));
    } catch {
      note(demoMsg, offline);
    } finally {
      for (const b of all) {
        b.disabled = false;
      }
      btn.removeAttribute("aria-busy");
    }
  };

  // renderSwitch 在頂列列出另外幾位示範身分（只有示範身分登入時）：點了就換人，不用回登入頁。
  const renderSwitch = () => {
    switchList.textContent = "";
    const others = me && me.demo ? personas.filter((p) => p.id !== me.id) : [];
    switchBox.hidden = others.length === 0;
    for (const p of others) {
      const b = clone("tpl-switch");
      const role = label(names.role, p.role);
      put(b, "name", p.name);
      put(b, "role", role);
      b.setAttribute("aria-label", "換成 " + p.name + "（" + role + "）");
      b.addEventListener("click", () => switchTo(p));
      switchList.append(b);
    }
  };

  // switchTo 換成另一位示範身分：先登入新的那一位，成功了才清掉畫面、登出舊的權杖；沒換成就留在原本的人。
  // 回沒換成的原因（換成了回空字串）：抽屜裡的「換成…去核准」要把原因寫在結果框，頁面上的訊息被抽屜擋住。
  const switchTo = async (p) => {
    const old = session;
    const buttons = Array.from(switchList.querySelectorAll("button"));
    for (const b of buttons) {
      b.disabled = true;
    }
    note(workMsg, "");
    let fail = "";
    try {
      const { status, data } = await call("POST", "demo/sessions", "", { persona: p.persona });
      if (status === 201 && data && data.token) {
        const keep = current;
        stopTimers();
        if (drawer.open) {
          drawer.close();
        }
        resetWork();
        begin(data, keep);
        note(workMsg, "已換成 " + p.name + "（" + label(names.role, p.role) + "）。", "ok");
        if (old) {
          call("DELETE", "session", old.token).catch(() => {
            // 連不上也照樣換人；舊的權杖到期就失效
          });
        }
        return "";
      }
      fail = demoFail(status);
    } catch {
      fail = offline;
    }
    note(workMsg, fail);
    for (const b of buttons) {
      b.disabled = false;
    }
    return fail;
  };

  // ---- 工作台：導覽 ----
  const views = { player: byId("view-player"), matches: byId("view-matches"), requests: byId("view-requests"), audit: byId("view-audit") };
  const viewAction = { player: "player.view", matches: "match.view", requests: "request.view", audit: "audit.view" }; // 能做這個動作才看得到那一項
  const navs = Array.from(document.querySelectorAll(".nav-item"));
  const workMsg = byId("work-msg");
  const viewAllowed = (v) => can(viewAction[v]);
  let current = "player";

  const show = (v, focus) => {
    current = v;
    for (const b of navs) {
      if (b.dataset.view === v) {
        b.setAttribute("aria-current", "page");
      } else {
        b.removeAttribute("aria-current");
      }
    }
    for (const [name, el] of Object.entries(views)) {
      el.hidden = name !== v;
    }
    if (v === "matches" && lookup) {
      describeRange();
    }
    if (v === "requests") {
      loadRequests(false);
    }
    if (v === "audit") {
      loadAudit();
    }
    if (focus) {
      views[v].querySelector("h2").focus();
    }
  };
  for (const b of navs) {
    b.addEventListener("click", () => {
      note(workMsg, ""); // 換身分的確認只留到下一次切換檢視
      show(b.dataset.view, false);
    });
  }

  // pickView 是換人之後要看的檢視：能核准的人看待決申請，其他人留在原本的檢視，不能看的就到第一個能看的。
  const pickView = (prefer) => {
    const first = Object.keys(views).find(viewAllowed);
    if (prefer === undefined) {
      return first;
    }
    if (can("request.approve") && viewAllowed("requests")) {
      return "requests";
    }
    return viewAllowed(prefer) ? prefer : first;
  };

  const enterBench = (who, prefer) => {
    me = who;
    fillGames();
    renderSwitch();
    readLimits(me.limits);
    setupMatches();
    byId("me-name").textContent = me.name || me.id;
    const roles = (me.roles || []).map((r) => label(names.role, r)).join("、");
    byId("me-roles").textContent = me.demo ? roles + "・示範" : roles;
    byId("me-until").textContent = "登入到 " + taipei(session.expires_at) + "（台北）";
    // 上次登入：不是自己登的就看得出來。示範身分人人可登，沒有「上次」。
    // 登入紀錄已滿時這一次沒記下來，伺服器給的那一筆不是真的上一次，照實說
    const last = byId("me-last");
    if (me.sign_ins_full) {
      last.textContent = "登入紀錄已滿，上次登入不準";
    } else {
      last.textContent = me.last_sign_in ? "上次登入 " + taipei(me.last_sign_in) : "沒有更早的登入紀錄";
    }
    last.hidden = me.demo;
    for (const b of navs) {
      b.hidden = !viewAllowed(b.dataset.view);
    }
    byId("req-note").textContent =
      "超過門檻的調整要另一位核准人決定；提出的人不能決定自己的申請。" +
      (limitsOk ? "申請 " + span(limits.request_ttl_seconds) + "內沒有人決定就失效。" : "");
    amountText = limitsOk ? "正整數，單筆最多 " + plain(limits.adjust_limit) + "；寫 1,000、1，000 或全形數字都可以" : noLimitsText;
    intro.hidden = true;
    signinArea.hidden = true;
    bench.hidden = false;
    const first = pickView(prefer);
    if (!first) {
      note(workMsg, "你的帳號沒有可以在這一頁做的事；需要權限請找管理者。", "info");
      for (const el of Object.values(views)) {
        el.hidden = true;
      }
    } else {
      show(first, false);
      if (first === "player") {
        playerId.focus();
      } else {
        views[first].querySelector("h2").focus();
      }
    }
    loadRequests(true);
    clearTimeout(expiryTimer);
    expiryTimer = setTimeout(expire, Math.max(0, Date.parse(session.expires_at) - Date.now()));
    pollTimer = setInterval(() => {
      if (document.visibilityState === "visible") {
        loadRequests(true);
      }
    }, 30000);
  };

  // resetWork 清掉登入後的所有內容（登出、過期時），下一個登入的人看不到上一位的資料。
  const resetWork = () => {
    note(workMsg, "");
    player = null;
    playerBox.hidden = true;
    note(playerMsg, "");
    search.reset();
    describeGame();
    resetMatches();
    requests = [];
    stuck = [];
    stuckList.textContent = "";
    stuckBox.hidden = true;
    decisions.clear();
    asking.clear();
    holding.clear();
    reqList.textContent = "";
    reqDone.textContent = "";
    note(reqMsg, "");
    audit = { records: [], next: 0 };
    auditRows.textContent = "";
    note(auditMsg, "");
    held = null;
    unlockAdjust();
  };

  // ---- 玩家查詢 ----
  const search = byId("search");
  const playerId = byId("player-id");
  const playerHint = byId("player-hint");
  const playerHintText = playerHint.textContent;
  const gameSel = byId("game");
  const gameHint = byId("game-hint");
  const playerMsg = byId("player-msg");
  const playerBox = byId("player");
  const openBtn = byId("open-adjust");
  const blocked = byId("adjust-blocked");
  // validId 和服務的 gm.ValidID 相同：1 到 128 個英數字或 ._:-，不能只是「.」或「..」
  const validId = (id) => /^[A-Za-z0-9._:-]{1,128}$/.test(id) && id !== "." && id !== "..";
  const badId = "識別碼是 1 到 128 個英數字或 . _ : -，不含空白，也不能只有 . 或 ..";
  let player = null; // GET /v1/players/{game}/{player} 的回應
  // points：這款有跨局的積分（功能 points）。沒有的（搶記憶體）沒有餘額、不能調整（驗收 g-mr-gm-lookup ML3）。
  const points = (g) => !!g && (g.features || []).includes("points");

  // fillGames 列出遊戲：示範身分登入時，示範身分不能動的款式（已接上遊戲的真帳）寫明並停用，預設選第一款能調整的
  // （能動、有積分；預備站全部接上之後是清單最後的示範帳本），一款都沒有才退回第一款能動的。
  const fillGames = () => {
    const demo = !!me && me.demo;
    gameSel.textContent = "";
    const usable = (g) => !(demo && !g.demo);
    const first = games.find((g) => usable(g) && points(g)) || games.find(usable);
    for (const g of games) {
      const o = document.createElement("option");
      const off = demo && !g.demo;
      o.value = g.id;
      o.textContent =
        g.name + (off ? "（已接上遊戲，示範身分不能動）" : !points(g) ? "（沒有積分）" : g.connected ? "（已接上遊戲）" : "（只在後台）");
      o.disabled = off;
      o.defaultSelected = g === first;
      gameSel.append(o);
    }
    search.reset();
    describeGame();
  };
  const describeGame = () => {
    const g = games.find((x) => x.id === gameSel.value);
    // 清單那一列有說明就照說明講（示範帳本、搶記憶體），沒有才用通用的句子。
    gameHint.textContent = !g
      ? ""
      : g.note
        ? g.note
        : !points(g)
          ? "沒有跨局的積分可以調整"
          : g.connected
            ? "調整直接記進遊戲的帳"
            : "還沒接上，調整只記在後台";
  };
  gameSel.addEventListener("change", describeGame);

  // 沒有積分的遊戲：調整按鈕與抽屜整個拿掉（元素不存在，不是停用）；換回有積分的遊戲再放回原位。
  const adjustParts = [openBtn, byId("drawer")].map((el) => ({ el, slot: document.createComment(el.id) }));
  const placeAdjust = (on) => {
    for (const { el, slot } of adjustParts) {
      if (on && slot.parentNode) {
        slot.replaceWith(el);
      } else if (!on && el.parentNode) {
        el.replaceWith(slot);
      }
    }
  };

  const renderPlayer = (p) => {
    player = p;
    byId("p-label").textContent = "玩家・" + p.game_name;
    byId("p-id").textContent = p.player;
    placeAdjust(p.points);
    toMatches.hidden = !canLookUp(gameOf(p.game));
    byId("p-balance-box").hidden = !p.points;
    byId("p-kind-box").hidden = !p.points;
    byId("adj-part").hidden = !p.points;
    if (!p.points) {
      byId("p-kind-note").textContent = gameOf(p.game).note || "";
      blocked.hidden = true;
      playerBox.hidden = false;
      return;
    }
    byId("p-balance").textContent = plain(p.balance);
    const kind = byId("p-kind");
    kind.textContent = p.connected ? "已接上遊戲" : "只在後台";
    kind.className = p.connected ? "pill real" : "pill stub";
    byId("p-kind-note").textContent =
      gameOf(p.game).note ||
      (p.connected
        ? "調整直接記進遊戲的帳：玩家重新整理或下一局就看得到。"
        : p.game_name + "還沒接上：調整只記在後台，遊戲畫面看不到。");
    let why = "";
    if (!can("points.adjust")) {
      why = can("request.approve") ? "核准角色不能提出調整：提出與核准由不同的人做。" : "你的角色只能查詢，不能調整。";
    } else if (me.demo && p.connected) {
      why = "示範身分不能動接上遊戲的帳；要用正式帳號登入。";
    }
    blocked.textContent = why;
    blocked.hidden = why === "";
    openBtn.hidden = why !== "";
    const rows = byId("adj-rows");
    rows.textContent = "";
    for (const a of p.adjustments || []) {
      const tr = clone("tpl-adj");
      put(tr, "at", taipei(a.at));
      if (a.request) {
        putId(tr, "src", a.request, "申請 ");
      } else {
        put(tr, "src", "直接調整");
      }
      const by = a.by_name || a.by;
      const taken = a.taken_by ? "，接手：" + (a.taken_by_name || a.taken_by) : "";
      const who = (a.approved_by ? "提出：" + by + "，核准：" + (a.approved_by_name || a.approved_by) : by) + taken;
      put(tr, "what", a.reason + "（" + who + "）" + (a.demo ? "・示範" : ""));
      const amt = part(tr, "amount");
      amt.textContent = signed(a.amount);
      tint(amt, a.amount);
      rows.append(tr);
    }
    const none = rows.childElementCount === 0;
    const empty = byId("adj-empty");
    empty.textContent = none ? "這位玩家在" + p.game_name + "還沒有後台調整。" : "";
    empty.hidden = !none;
    byId("adj-wrap").hidden = none;
    playerBox.hidden = false;
  };

  const loadPlayer = async (game, id) => {
    note(playerMsg, "查詢中…", "info");
    let r;
    try {
      r = await send("GET", "players/" + encodeURIComponent(game) + "/" + encodeURIComponent(id));
    } catch {
      note(playerMsg, offline);
      return false;
    }
    if (r.status === 401) {
      return false;
    }
    if (r.status === 200 && r.data) {
      note(playerMsg, "");
      renderPlayer(r.data);
      return true;
    }
    player = null;
    playerBox.hidden = true;
    switch (r.status) {
      case 404:
        note(playerMsg, "查無玩家「" + id + "」：" + gameName(game) + "裡沒有這位玩家，請確認識別碼與遊戲。");
        break;
      case 400:
        note(playerMsg, "識別碼或遊戲的格式不對。");
        break;
      case 403:
        note(playerMsg, r.data && r.data.code === "demo_game" ? "示範身分不能查接上遊戲的帳。" : "你的帳號不能查玩家。");
        break;
      default:
        note(playerMsg, readFail(r.status));
    }
    return false;
  };

  search.addEventListener("submit", (ev) => {
    ev.preventDefault();
    const id = playerId.value.trim();
    const ok = validId(id);
    mark(playerHint, playerId, ok ? "" : badId, playerHintText);
    if (!ok) {
      playerId.focus();
      return;
    }
    loadPlayer(gameSel.value, id);
  });

  const openPlayer = async (game, id) => {
    playerId.value = id;
    gameSel.value = game;
    describeGame();
    mark(playerHint, playerId, "", playerHintText);
    show("player", true);
    await loadPlayer(game, id);
  };

  // ---- 局紀錄（ADR-0005 決策 11）：查一位玩家的局與一局的明細；每查一次服務都先寫一筆稽核紀錄 ----
  const matchForm = byId("match-search");
  const mPlayer = byId("m-player");
  const mGame = byId("m-game");
  const mFrom = byId("m-from");
  const mTo = byId("m-to");
  const mReason = byId("m-reason");
  const mPlayerHint = byId("m-player-hint");
  const mRangeHint = byId("m-range-hint");
  const mReasonHint = byId("m-reason-hint");
  const mPlayerText = mPlayerHint.textContent;
  const mReasonText = mReasonHint.textContent;
  const matchBlocked = byId("match-blocked");
  const matchMsg = byId("match-msg");
  const matchList = byId("match-list");
  const matchRows = byId("match-rows");
  const matchDetail = byId("match-detail");
  const shotRows = byId("shot-rows");
  const matchGo = byId("match-go");
  const matchMore = byId("match-more");
  const toMatches = byId("to-matches");
  const matchSample = byId("match-sample");
  const listTitle = byId("match-list-title");
  const detailTitle = byId("match-detail-title");
  const listText = listTitle.textContent;
  const detailText = detailTitle.textContent;
  const goText = matchGo.textContent;
  const moreText = matchMore.textContent;
  let lookup = null; // 查詢的上限 { range, age, perHour }；服務少給任何一項就是 null，不給查
  let asked = null; // 畫面上這份清單是怎麼查的：下一頁與明細都照它，不看欄位現在的值；sample 為真的是範例，不送查詢
  let next = ""; // 更舊一頁的游標；空的是沒有了
  let matchRound = 0; // 清空一次加一：回來時對不上的結果丟掉
  let lookingUp = false; // 一次只送一個查詢：每一次都算額度、都寫稽核紀錄
  let backTo = null; // 從明細回到清單時，焦點要回去的按鈕

  const hasMatches = (g) => (g.features || []).includes("matches");
  const canLookUp = (g) => can("match.view") && !me.demo && !!lookup && g.connected && hasMatches(g);

  // 日期是台北時區的 YYYY-MM-DD，字串比大小就是比先後；加減天數時當成 UTC 的午夜算。
  const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Taipei" }).format(new Date());
  const addDays = (d, n) => new Date(Date.parse(d) + n * 86400000).toISOString().slice(0, 10);
  const monthDay = (d) => d.slice(5).replace("-", "/");
  const oldest = () => addDays(today(), -lookup.age);

  const rangeProblem = () => {
    const from = mFrom.value;
    const to = mTo.value;
    if (!from || !to) {
      return { el: from ? mTo : mFrom, text: "起日和訖日都要選" };
    }
    if (to > today()) {
      return { el: mTo, text: "訖日不能晚於今天" };
    }
    if (from < oldest()) {
      return { el: mFrom, text: "只查得到最近 " + lookup.age + " 天，起日最早 " + oldest().replace(/-/g, "/") };
    }
    if (from > to) {
      return { el: mFrom, text: "起日不能晚於訖日" };
    }
    return addDays(from, lookup.range) <= to ? { el: mFrom, text: "一次最多查 " + lookup.range + " 天" } : null;
  };
  // describeRange 更新選得到的日期與範圍的說明，並清掉上一次標的問題。
  const describeRange = () => {
    for (const el of [mFrom, mTo]) {
      el.min = oldest();
      el.max = today();
      el.setAttribute("aria-invalid", "false");
    }
    const days = rangeProblem() ? 0 : (Date.parse(mTo.value) - Date.parse(mFrom.value)) / 86400000 + 1;
    mRangeHint.className = "hint";
    mRangeHint.textContent =
      (days ? monthDay(mFrom.value) + " 到 " + monthDay(mTo.value) + "，共 " + days + " 天（台北時間）；" : "台北時間；") +
      "一次最多 " + lookup.range + " 天，最早查到 " + monthDay(oldest());
  };
  // follow：改了一天，範圍超過上限或前後顛倒時另一天跟著移動；改成選不到的日期就不動，送出時再說。
  const follow = (moved) => {
    const v = moved.value;
    if (v && v >= oldest() && v <= today()) {
      const span = lookup.range - 1;
      if (moved === mFrom && (!mTo.value || mTo.value < v || mTo.value > addDays(v, span))) {
        mTo.value = addDays(v, span) < today() ? addDays(v, span) : today();
      }
      if (moved === mTo && (!mFrom.value || mFrom.value > v || mFrom.value < addDays(v, -span))) {
        mFrom.value = addDays(v, -span) > oldest() ? addDays(v, -span) : oldest();
      }
    }
    describeRange();
  };
  mFrom.addEventListener("change", () => follow(mFrom));
  mTo.addEventListener("change", () => follow(mTo));

  // clearMatches 清掉查到的局與明細，回到只有表單的樣子；還在路上的查詢回來時對不上 matchRound，會被丟掉。
  const clearMatches = () => {
    matchRound++;
    lookingUp = false;
    asked = null;
    next = "";
    backTo = null;
    matchGo.disabled = false;
    matchGo.textContent = goText;
    matchMore.disabled = false;
    matchMore.textContent = moreText;
    note(matchMsg, "");
    sayMore("");
    matchRows.textContent = "";
    byId("match-count").textContent = "";
    matchList.hidden = true;
    clearDetail();
  };
  const clearDetail = () => {
    shotRows.textContent = "";
    for (const id of ["md-at", "md-net", "md-wagered", "md-paid", "md-chips", "md-score", "md-player", "md-match", "match-facts", "shot-note", "shot-empty"]) {
      byId(id).textContent = "";
    }
    matchDetail.hidden = true;
    matchForm.hidden = matchBlocked.textContent !== "";
  };
  const clearMarks = () => {
    mark(mPlayerHint, mPlayer, "", mPlayerText);
    mark(mReasonHint, mReason, "", mReasonText);
  };
  const resetMatches = () => {
    matchForm.reset();
    clearMarks();
    clearMatches();
  };

  // 示範身分看的範例（驗收 MS14）：編的、寫死在這裡，清單與明細都不送查詢。一發是 [目標, 押注, 派彩]，目標空的是退款；
  // 總額與期末籌碼（期初 1,000）由逐筆加出來，清單、總額與逐筆不會對不上。
  const sampleMatch = (match, endedAt, seat, score, shots) => {
    const all = shots.map(([target, bet, payout], seq) => ({ seq, at_ms: Date.parse(endedAt) - 80000 + seq * 5300, target, bet, payout, build: "v1.1.3" }));
    const settlements = all.filter((s) => s.target !== "");
    const refunds = all.filter((s) => s.target === "").map((s) => ({ seq: s.seq, at_ms: s.at_ms, amount: s.bet, build: s.build }));
    const wagered = settlements.reduce((sum, s) => sum + s.bet, 0);
    const paid = settlements.reduce((sum, s) => sum + s.payout, 0);
    return { match, ended_at: endedAt, rules_version: 3, seat, score, chips: 1000 + paid - wagered, wagered, paid_out: paid, settlements, refunds };
  };
  const samplePlayer = "0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f";
  const sampleMatches = [
    sampleMatch("6f1e2d3c-4b5a-4968-8776-655443322110", "2026-12-16T03:12:40Z", 0, 2210, [
      ["memory-card", 5, 0], ["memory-card", 5, 10], ["ssd", 5, 0], ["", 5, 0], ["memory-module", 2, 10], ["refurb", 5, 0], ["memory-card", 1, 2],
      ["", 2, 0], ["gpu-boss", 5, 0], ["gpu-boss", 5, 500], ["ssd", 2, 20], ["memory-module", 5, 0], ["memory-card", 5, 10], ["refurb", 1, 0],
    ]),
    sampleMatch("5e0d1c2b-3a49-4857-9665-544332211009", "2026-12-15T13:40:05Z", 2, 980, [
      ["ssd", 5, 0], ["ssd", 5, 20], ["gpu-boss", 5, 0], ["gpu-boss", 5, 0], ["", 5, 0], ["memory-module", 5, 0], ["refurb", 2, 0], ["memory-card", 5, 10], ["gpu-boss", 5, 0],
    ]),
    sampleMatch("4d9c0b1a-2938-4746-8554-433221100998", "2026-12-14T12:05:30Z", 1, 1000, []),
  ];
  const showSample = (game) => {
    asked = { game, player: samplePlayer, from: "2026-12-14", to: "2026-12-16", sample: true };
    addMatches({ matches: sampleMatches });
  };

  // setupMatches 依登入的人與環境決定這一項能不能查：不能查就原地寫原因、不出現表單（驗收 MS2、MS8）；示範身分另外放一份範例。
  const setupMatches = () => {
    clearMatches();
    const l = me.limits || {};
    const whole = (v) => Number.isSafeInteger(v) && v >= 1;
    const ok = whole(l.lookup_range_days) && whole(l.lookup_age_days) && whole(l.lookups_per_hour);
    lookup = ok ? { range: l.lookup_range_days, age: l.lookup_age_days, perHour: l.lookups_per_hour } : null;
    const all = games.filter(hasMatches);
    const usable = all.filter((g) => g.connected);
    const list = all.map((g) => g.name).join("、");
    byId("match-note").textContent = "查一位玩家在" + (list || "遊戲裡") + "玩過的局，以及一局裡的每一筆押注與派彩；只看得到他自己的座位。";
    let why = "";
    if (me.demo) {
      why = "示範身分不能查局紀錄：這裡查的是真人的遊玩紀錄，示範身分人人都能用，所以只開放給正式的客服與營運帳號。";
    } else if (!lookup) {
      why = "GM 服務沒有給查詢的上限，現在不能查；請重新整理頁面，還是這樣請找管理者。";
    } else if (usable.length === 0) {
      why = "這個環境沒有接上" + (list || "能查局紀錄的遊戲") + "，查不到局紀錄。";
    }
    matchBlocked.textContent = why;
    matchBlocked.hidden = why === "";
    matchForm.hidden = why !== "";
    const sample = !!me.demo && all.length > 0;
    matchSample.hidden = !sample;
    listTitle.textContent = (sample ? "範例：" : "") + listText;
    detailTitle.textContent = (sample ? "範例：" : "") + detailText;
    if (sample) {
      showSample(all[0].id);
    }
    mGame.textContent = "";
    for (const g of usable) {
      const o = document.createElement("option");
      o.value = g.id;
      o.textContent = g.name;
      mGame.append(o);
    }
    byId("m-game-box").hidden = usable.length < 2; // 只有一款時不用選，上面的說明已經寫了是哪一款
    if (why === "") {
      mTo.value = today();
      mFrom.value = addDays(today(), 1 - lookup.range);
      describeRange();
      byId("match-quota").textContent =
        "每次查詢都寫進稽核紀錄。清單的每一頁、每一局的明細各算一次，每個帳號每小時最多 " + lookup.perHour + " 次。";
    }
  };

  const lookupFail = (status, data) => {
    switch (data && data.code) {
      case "no_match":
        return "查不到這一局：這位玩家沒有坐這一局，或它已經超過 " + lookup.age + " 天。";
      case "no_lookup":
        return "這個環境沒有接上這款遊戲，查不到局紀錄。";
      case "demo_game":
      case "forbidden":
        return "你的帳號不能查局紀錄。";
      case "rate_limited":
        return "查得太頻繁：每個帳號每小時最多查 " + lookup.perHour + " 次，請過一分鐘再試。";
      case "busy":
        return "遊戲那邊查詢的人太多，請過一分鐘再試。";
      case "store_full":
        return "稽核紀錄滿了：查詢要先寫進紀錄，寫不進去就不能查。請找管理者。";
      case "unavailable":
        return "遊戲沒有回應，這次查不到，請稍後再試。";
      case "invalid":
        return "內容不合規定（例如日期超出範圍，或原因有看不見的字元），沒有查。";
      default:
        return "GM 服務出了問題（" + status + "），請稍後再試。";
    }
  };
  // ask 送一次查詢：等的時候按鈕停用；查不到把原因交給 say、回 null。登出、換人或清空之後才回來的結果丟掉，也回 null。
  const ask = async (path, body, btn, say) => {
    const round = matchRound;
    const text = btn.textContent;
    lookingUp = true;
    btn.disabled = true;
    btn.textContent = "查詢中…";
    say("");
    let r = null;
    try {
      r = await send("POST", path, body);
    } catch {
      r = null;
    }
    if (round !== matchRound) {
      return null;
    }
    lookingUp = false;
    btn.disabled = false;
    btn.textContent = text;
    if (r && r.status === 200 && r.data) {
      return r.data;
    }
    say(r ? lookupFail(r.status, r.data) : offline);
    return null;
  };

  // net 是這一局的輸贏：派彩減押注（退款的押注本來就不算在押注總額裡）。
  const putNet = (el, m) => {
    const n = m.paid_out - m.wagered;
    el.textContent = signed(n);
    tint(el, n);
  };
  const addMatches = (data) => {
    next = data.next || "";
    for (const m of data.matches || []) {
      const tr = clone("tpl-match");
      const at = taipei(m.ended_at);
      put(tr, "at", at);
      putNet(part(tr, "net"), m);
      put(tr, "wagered", plain(m.wagered));
      put(tr, "paid", plain(m.paid_out));
      put(tr, "chips", plain(m.chips));
      put(tr, "score", plain(m.score));
      const id = part(tr, "match");
      id.textContent = m.match.length > 8 ? m.match.slice(0, 8) + "…" : m.match;
      id.title = m.match;
      const open = part(tr, "open");
      open.setAttribute("aria-label", "看 " + at + " 那一局的明細");
      open.addEventListener("click", () => openDetail(m, tr));
      matchRows.append(tr);
    }
    const n = matchRows.childElementCount;
    byId("match-count").textContent =
      "玩家 " + asked.player + "，" + monthDay(asked.from) + " 到 " + monthDay(asked.to) + "：" +
      (next ? "已列出 " + n + " 局，還有更舊的；新的在上面。" : "共 " + n + " 局" + (n ? "，新的在上面。" : "。"));
    byId("match-empty").hidden = n > 0;
    byId("match-wrap").hidden = n === 0;
    matchMore.hidden = next === "";
    matchList.hidden = false;
  };
  const sayMore = (text) => {
    const el = byId("match-more-msg");
    el.textContent = text;
    el.hidden = text === "";
  };

  matchForm.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    if (lookingUp) {
      return;
    }
    const q = { game: mGame.value, player: mPlayer.value.trim(), reason: mReason.value.trim(), from: mFrom.value, to: mTo.value };
    const okPlayer = validId(q.player);
    const range = rangeProblem();
    const badReason = textProblem(mReason.value, true, "原因");
    mark(mPlayerHint, mPlayer, okPlayer ? "" : badId, mPlayerText);
    mark(mReasonHint, mReason, badReason, mReasonText);
    describeRange();
    if (range) {
      mark(mRangeHint, range.el, range.text, "");
    }
    if (!okPlayer || range || badReason) {
      (!okPlayer ? mPlayer : range ? range.el : mReason).focus();
      return;
    }
    clearMatches();
    const data = await ask("matches", q, matchGo, (text) => note(matchMsg, text));
    if (data) {
      asked = q;
      addMatches(data);
    }
  });

  matchMore.addEventListener("click", async () => {
    if (lookingUp || !asked || !next) {
      return;
    }
    const data = await ask("matches", Object.assign({}, asked, { before: next }), matchMore, sayMore);
    if (data) {
      addMatches(data);
    }
  });

  // openDetail 查一局的明細，換掉清單的位置；清單留著，回來時不重新查（每查一次都算額度、都寫稽核紀錄）。
  const openDetail = async (m, tr) => {
    if (lookingUp || !asked) {
      return;
    }
    const say = (text) => {
      put(tr, "err", text);
      part(tr, "err").hidden = text === "";
    };
    const btn = part(tr, "open");
    const body = { game: asked.game, player: asked.player, reason: asked.reason, match: m.match };
    const d = asked.sample ? m : await ask("match", body, btn, say);
    if (d) {
      backTo = btn;
      renderDetail(d);
    }
  };

  const shotTime = (ms) =>
    new Date(ms).toLocaleTimeString("zh-TW", {
      timeZone: "Asia/Taipei", hour: "2-digit", minute: "2-digit", second: "2-digit", fractionalSecondDigits: 1, hourCycle: "h23",
    });
  const renderDetail = (d) => {
    const targets = gameOf(asked.game).targets || {};
    const targetName = (code) => (Object.hasOwn(targets, code) ? targets[code] : code); // 清單沒列的代號照原樣寫
    const settled = d.settlements || [];
    const refunds = d.refunds || [];
    const shots = settled
      .map((x) => ({ x, target: targetName(x.target), bet: plain(x.bet), payout: plain(x.payout), won: x.payout, refund: false }))
      .concat(refunds.map((x) => ({ x, target: "", bet: "—", payout: "退回 " + plain(x.amount), won: 0, refund: true }))) // 押注欄不放數字：整欄加起來要等於押注總額
      .sort((a, b) => a.x.seq - b.x.seq);
    byId("md-at").textContent = taipei(d.ended_at);
    putNet(byId("md-net"), d);
    byId("md-wagered").textContent = plain(d.wagered);
    byId("md-paid").textContent = plain(d.paid_out);
    byId("md-chips").textContent = plain(d.chips);
    byId("md-score").textContent = plain(d.score);
    const builds = Array.from(new Set(shots.map((s) => s.x.build))).join("、");
    byId("md-player").textContent = asked.player;
    byId("md-match").textContent = d.match;
    byId("match-facts").textContent =
      "座位編號 " + d.seat + "；規則版本 " + d.rules_version + (builds ? "；用戶端版本 " + builds : "");
    shotRows.textContent = "";
    for (const s of shots) {
      const tr = clone("tpl-shot");
      put(tr, "seq", String(s.x.seq));
      put(tr, "at", shotTime(s.x.at_ms));
      put(tr, "target", s.target);
      part(tr, "refund").hidden = !s.refund;
      tr.classList.toggle("refund", s.refund);
      put(tr, "bet", s.bet);
      put(tr, "payout", s.payout);
      tint(part(tr, "payout"), s.won);
      shotRows.append(tr);
    }
    const none = shots.length === 0;
    const back = refunds.reduce((sum, x) => sum + x.amount, 0);
    byId("shot-note").textContent = none
      ? ""
      : "結算 " + settled.length + " 筆；" +
        (refunds.length ? "退款 " + refunds.length + " 筆共 " + plain(back) + "：有底色的列，押注已經退回，不算進押注與派彩總額。" : "沒有退款。");
    byId("shot-empty").textContent = !none
      ? ""
      : d.wagered > 0 || d.paid_out > 0
        ? "這一局只留下總額，沒有逐筆紀錄，對不了每一發。"
        : "這位玩家整局沒有任何一筆結算或退款。";
    byId("shot-empty").hidden = !none;
    byId("shot-wrap").hidden = none;
    byId("match-back-end").hidden = shots.length <= 12; // 表長到看不到上面那顆時，底下再放一顆
    matchForm.hidden = true;
    matchList.hidden = true;
    matchDetail.hidden = false;
    byId("match-detail-title").focus();
  };
  const backToList = () => {
    clearDetail();
    matchList.hidden = false;
    if (backTo) {
      backTo.focus();
    }
  };
  byId("match-back").addEventListener("click", backToList);
  byId("match-back-end").firstElementChild.addEventListener("click", backToList);

  // 從玩家卡片過來：帶著識別碼，只差原因；上一次查到的局先清掉。
  toMatches.addEventListener("click", () => {
    const p = player;
    if (!p) {
      return;
    }
    clearMatches();
    clearMarks();
    mPlayer.value = p.player;
    mGame.value = p.game;
    show("matches", false);
    mReason.focus();
  });

  // ---- 調整積分的抽屜 ----
  const drawer = byId("drawer");
  const adjust = byId("adjust");
  const dirs = Array.from(adjust.querySelectorAll('input[name="dir"]'));
  const amount = byId("amount");
  const amountHint = byId("amount-hint");
  const reason = byId("reason");
  const reasonHint = byId("reason-hint");
  const preview = byId("preview");
  const threshold = byId("threshold");
  const result = byId("adjust-result");
  const submitBtn = byId("adjust-submit");
  const cancelBtn = byId("adjust-cancel");
  const closeBtn = byId("drawer-close");
  let amountText = "";
  let held = null; // 結果不明、要用同一個編號重送的那一筆：{ id, game, player, amount, reason }
  let handoff = null; // 示範身分送出申請後，主按鈕改成換到這位核准人（驗收 D8）；改了欄位或重開抽屜就回到送出
  let busy = false;

  // approver 是示範身分送出申請後要換去核准的那一位：另一位能核准的示範身分。正式帳號沒有，按鈕照舊。
  const approver = () => (me && me.demo ? personas.find((p) => p.id !== me.id && p.role === "approver") : undefined);
  const handoffText = (p) => "換成" + p.name + "去核准";
  const setHandoff = (p) => {
    handoff = p || null;
    cancelBtn.textContent = handoff ? "關閉" : "取消";
    if (handoff) {
      submitBtn.textContent = handoffText(handoff);
    }
  };

  // 金額：只收正整數（補發或扣回用上面的選項），千分位可以用半形或全形逗號，數字可以是全形；不改使用者填的字。
  const readAmount = (s) => {
    const half = s.replace(/[０-９]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0)).replace(/，/g, ",").trim();
    if (half === "") {
      return { n: 0, error: "" };
    }
    if (!limitsOk) {
      return { n: 0, error: noLimitsText };
    }
    const raw = /^[0-9]{1,3}(,[0-9]{3})+$/.test(half) ? half.replace(/,/g, "") : half;
    if (!/^[0-9]+$/.test(raw)) {
      return { n: 0, error: "金額只能填正整數，例如 300 或 1,000；要扣回請選上面的「扣回」" };
    }
    const n = Number(raw);
    if (n === 0) {
      return { n: 0, error: "金額要大於 0" };
    }
    if (n > limits.adjust_limit) {
      return { n: 0, error: "單筆最多 " + plain(limits.adjust_limit) };
    }
    return { n, error: "" };
  };
  const textProblem = (s, required, what) => {
    if (s.trim() === "") {
      return required ? "請寫" + what : "";
    }
    if (bytes(s) > maxText) {
      return what + "太長，請刪短一些";
    }
    if (invisible.test(s)) {
      return what + "裡有看不見的控制字元，請重打一次";
    }
    return "";
  };

  // usedQuota 估「我」在時間範圍內對這位玩家直接生效的調整合計（取絕對值）：服務用同一個規則決定要不要成為申請。
  const usedQuota = () => {
    const since = Date.now() - limits.adjust_window_seconds * 1000;
    let used = 0;
    for (const a of player.adjustments || []) {
      if (a.by === me.id && !a.approved_by && Date.parse(a.at) > since) {
        used += Math.abs(a.amount);
      }
    }
    return used;
  };

  // refresh 依目前填的內容更新抽屜：欄位下的說明或問題、預覽、門檻說明、主要按鈕的字。tried 時空白也標成問題。
  const refresh = (tried) => {
    if (held || !player) {
      return { ok: false };
    }
    const credit = dirs[0].checked;
    const a = readAmount(amount.value);
    let amountBad = a.error || (tried && a.n === 0 ? "請填金額" : "");
    if (!amountBad && a.n > 0 && !credit && a.n > player.balance) {
      amountBad = "扣回 " + plain(a.n) + " 之後餘額會小於 0（目前 " + plain(player.balance) + "）";
    }
    mark(amountHint, amount, amountBad, amountText);
    const reasonBad = textProblem(reason.value, tried, "原因");
    mark(
      reasonHint,
      reason,
      reasonBad,
      "必填，寫進帳本附註與稽核紀錄；還能寫 " + (reason.maxLength - reason.value.length) + " 字" +
        (me && me.demo ? "。這是共用示範資料，請不要填真實個資" : ""),
    );
    const ok = a.n > 0 && !amountBad;
    const used = usedQuota();
    const total = used + a.n;
    const th = limits.adjust_threshold;
    const over = ok && total > th;
    const win = span(limits.adjust_window_seconds);
    const sofar = used ? "你 " + win + "內已直接調整這位玩家 " + plain(used) + "，加上這筆合計 " + plain(total) : "這筆 " + plain(a.n);
    if (!limitsOk) {
      threshold.textContent = "";
    } else if (!ok) {
      threshold.textContent =
        win + "內對同一位玩家直接生效的調整合計超過 " + plain(th) + " 時，那一筆要另一位核准人核准。" +
        (used ? "你 " + win + "內已直接調整這位玩家 " + plain(used) + "。" : "");
    } else if (over) {
      threshold.textContent = sofar + "，超過門檻 " + plain(th) + "：送出後成為申請，要另一位核准人在 " + span(limits.request_ttl_seconds) + "內核准。";
    } else {
      threshold.textContent = sofar + "，在門檻 " + plain(th) + " 以內，送出後直接生效。";
    }
    threshold.classList.toggle("over", over);
    const delta = credit ? a.n : -a.n;
    preview.hidden = !ok;
    preview.textContent = ok
      ? "給 " + player.player + (credit ? " 補發 " : " 扣回 ") + plain(a.n) + "：餘額 " + plain(player.balance) + " → " +
        plain(player.balance + delta) + (over ? "，核准後才生效。" : "，送出後直接生效。") + (player.connected ? "" : "只記在後台，遊戲畫面看不到。")
      : "";
    submitBtn.textContent = handoff ? handoffText(handoff) : over ? "送出申請" : "送出調整";
    return { ok: ok && !reasonBad, delta, amountBad, reasonBad };
  };

  const showResult = (kind, title, body) => {
    result.className = "result";
    result.classList.toggle("pending", kind === "pending");
    result.classList.toggle("bad", kind === "bad");
    byId("result-title").textContent = title;
    byId("result-body").textContent = body;
    result.hidden = false;
  };

  const fillTarget = (game, id, balance) => {
    byId("d-player").textContent = id;
    byId("d-game").textContent = gameName(game);
    byId("d-balance").textContent = balance === undefined ? "" : "餘額 " + plain(balance);
  };

  const lockAdjust = () => {
    for (const el of [amount, reason, ...dirs]) {
      el.disabled = true;
    }
    submitBtn.textContent = "用同一個編號再送一次";
    cancelBtn.textContent = "放棄這筆";
  };
  const unlockAdjust = () => {
    for (const el of [amount, reason, ...dirs]) {
      el.disabled = false;
    }
    cancelBtn.textContent = "取消";
  };
  const clearAdjust = () => {
    amount.value = "";
    reason.value = "";
    dirs[0].checked = true;
  };

  const setBusy = (b) => {
    busy = b;
    for (const el of [submitBtn, cancelBtn, closeBtn]) {
      el.disabled = b;
    }
    if (b) {
      submitBtn.textContent = "送出中…";
    }
  };

  const openDrawer = () => {
    if (!player) {
      return;
    }
    setHandoff(null);
    if (held) {
      fillTarget(held.game, held.player);
      lockAdjust();
    } else {
      result.hidden = true;
      clearAdjust();
      fillTarget(player.game, player.player, player.balance);
      refresh(false);
    }
    drawer.showModal();
    (held ? submitBtn : amount).focus();
  };
  openBtn.addEventListener("click", openDrawer);
  drawer.addEventListener("cancel", (ev) => {
    if (busy) {
      ev.preventDefault();
    }
  });
  drawer.addEventListener("close", () => {
    if (!bench.hidden && !openBtn.hidden) {
      openBtn.focus();
    }
  });
  closeBtn.addEventListener("click", () => drawer.close());
  // 點抽屜外面的遮罩也是關掉（對話框本身沒有內距，點到的對象是對話框就是點在遮罩上）。
  drawer.addEventListener("click", (ev) => {
    if (ev.target === drawer && !busy) {
      drawer.close();
    }
  });
  for (const el of [amount, reason, ...dirs]) {
    el.addEventListener("input", () => {
      result.hidden = true;
      setHandoff(null);
      refresh(false);
    });
  }

  cancelBtn.addEventListener("click", async () => {
    if (!held) {
      drawer.close();
      return;
    }
    // 放棄結果不明的那一筆：不再重送；它可能其實生效了，重新讀玩家讓清單說了算。
    const h = held;
    held = null;
    unlockAdjust();
    clearAdjust();
    await loadPlayer(h.game, h.player);
    if (player) {
      fillTarget(player.game, player.player, player.balance);
      refresh(false);
    }
    showResult("pending", "已放棄這筆", "如果它其實生效了，會出現在玩家的後台調整清單；沒有出現就是沒有生效。");
    amount.focus();
  });

  adjust.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    if (busy) {
      return;
    }
    if (handoff) {
      // 「換成老周去核准」：換成核准人並打開待決申請（switchTo）；沒換成就留在抽屜，原因寫在結果框
      const p = handoff;
      const who = me ? me.name : "";
      setBusy(true);
      submitBtn.textContent = "換人中…";
      const fail = await switchTo(p);
      setBusy(false);
      if (fail) {
        submitBtn.textContent = handoffText(p);
        showResult("bad", "沒有換成" + p.name + "，還是 " + who, fail);
      }
      return;
    }
    let body = held;
    if (!body) {
      if (!player) {
        return;
      }
      const s = refresh(true);
      if (!s.ok) {
        (s.amountBad ? amount : reason).focus();
        return;
      }
      body = { id: newId(), game: player.game, player: player.player, amount: s.delta, reason: reason.value.trim() };
    }
    setBusy(true);
    let r = null;
    try {
      r = await send("POST", "adjust", body);
    } catch {
      r = null;
    }
    setBusy(false);
    if (r && r.status === 401) {
      return;
    }
    const out = r && r.status === 200 && r.data ? r.data : null;
    const what = body.player + " " + signed(body.amount);
    if (out && out.outcome === "done") {
      held = null;
      unlockAdjust();
      clearAdjust();
      const before = player && player.player === body.player && player.game === body.game ? player.balance : undefined;
      await loadPlayer(body.game, body.player);
      const after = player ? player.balance : undefined;
      fillTarget(body.game, body.player, after);
      refresh(false);
      const move = before !== undefined && after !== undefined ? "餘額 " + plain(before) + " → " + plain(after) + "；" : "";
      showResult(
        "",
        "已生效：" + what,
        move + (gameOf(body.game).connected ? "遊戲的帳與稽核紀錄都已寫入，玩家重新整理或下一局就看得到。" : "已記在後台與稽核紀錄，遊戲畫面看不到。"),
      );
      return;
    }
    if (out && out.outcome === "pending") {
      held = null;
      unlockAdjust();
      clearAdjust();
      refresh(false);
      showResult("pending", "已送出申請 " + shortId(out.request) + "（" + what + "）", "核准前餘額不變；要另一位核准人在 " + span(limits.request_ttl_seconds) + "內核准。");
      setHandoff(approver());
      loadRequests(true);
      return;
    }
    if (out && out.outcome === "refused") {
      held = null;
      unlockAdjust();
      refresh(false);
      showResult("bad", "沒有生效：" + label(names.code, out.code), "內容留著，改了可以再送。");
      return;
    }
    if (r && r.data && r.data.code === "target_changed") {
      held = null;
      unlockAdjust();
      clearAdjust();
      refresh(false);
      showResult("bad", "不確定有沒有生效", movedHint());
      return;
    }
    if (out || unknown(r)) {
      held = body;
      lockAdjust();
      showResult(
        "bad",
        "不確定有沒有生效",
        (r ? "GM 服務或遊戲的帳沒有回應。" : "連不上 GM 服務。") +
          "按「用同一個編號再送一次」會重送同一筆，服務保證不會做兩次；也可以按「放棄這筆」，再看玩家的調整清單確認。",
      );
      submitBtn.focus();
      return;
    }
    held = null;
    unlockAdjust();
    refresh(false);
    showResult("bad", "沒有生效", writeFail(r.status, r.data));
  });

  // ---- 待決申請 ----
  const reqList = byId("req-list");
  const reqDone = byId("req-done");
  const doneTitle = byId("done-title");
  const reqEmpty = byId("req-empty");
  const reqMsg = byId("req-msg");
  const openCount = byId("open-count");
  const stuckBox = byId("stuck");
  const stuckList = byId("stuck-list");
  let requests = []; // GET /v1/requests 的 requests
  let stuck = []; // 停用的帳號留下、等人接手的指令（GET /v1/audit/dangling 裡 stuck 的）
  const decisions = new Map(); // 申請編號 → 結果不明、要用同一個編號重送的決定 { id, kind, note }
  const asking = new Map(); // 申請編號 → 開著的確認步驟 { kind, note }（重新整理清單時保留）
  const holding = new Map(); // 卡住的指令編號 → { step: 開著的 takeover 或 closeout, moved: 接手時才知道換了位子, found, note }（重新整理清單時保留）
  const expiredAt = (q) => Date.parse(q.expires_at) <= Date.now();

  const leftText = (q) => {
    if (q.state !== "pending") {
      return label(names.state, q.state);
    }
    const mins = Math.ceil((Date.parse(q.expires_at) - Date.now()) / 60000);
    return mins > 0 ? "剩 " + mins + " 分" : "已過期";
  };

  const renderCount = () => {
    const n = requests.filter((q) => q.state === "pending" && !expiredAt(q)).length + stuck.length;
    openCount.textContent = String(n);
    openCount.classList.toggle("zero", n === 0);
  };

  const renderRequests = () => {
    renderCount();
    const open = requests
      .filter((q) => q.state === "pending" || q.state === "approving")
      .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at));
    const done = requests
      .filter((q) => q.state !== "pending" && q.state !== "approving")
      .sort((a, b) => Date.parse(b.decided_at || b.expires_at) - Date.parse(a.decided_at || a.expires_at))
      .slice(0, 20);
    reqList.textContent = "";
    for (const q of open) {
      reqList.append(card(q));
    }
    syncLocks();
    reqEmpty.hidden = open.length > 0;
    reqDone.textContent = "";
    for (const q of done) {
      const li = clone("tpl-done");
      putId(li, "id", q.id);
      const amt = part(li, "amount");
      amt.textContent = signed(q.amount);
      tint(amt, q.amount);
      put(li, "player", q.player);
      const taken = q.taken_by ? "，" + (q.taken_by_name || q.taken_by) + "接手完成" : "";
      const by = q.decided_by ? "（" + (q.decided_by_name || q.decided_by) + taken + "）" : "";
      put(li, "line", label(names.state, q.state) + by + (q.note ? "：" + q.note : ""));
      reqDone.append(li);
    }
    doneTitle.hidden = done.length === 0;
  };

  // syncLocks 讓一次只確認一筆：有一張卡片展開了確認步驟，其他卡片的「駁回」「核准」收起來，改寫一句說明（審查 #263 的建議）。
  const syncLocks = () => {
    const cards = Array.from(reqList.querySelectorAll("article[data-req]"));
    const active = cards.find((a) => asking.has(a.dataset.req));
    for (const a of cards) {
      const mine = asking.has(a.dataset.req);
      const locked = active !== undefined && a !== active && !mine;
      part(a, "decide").hidden = locked || mine;
      part(a, "wait").hidden = !locked;
    }
  };

  const card = (q) => {
    const el = clone("tpl-req");
    putId(el, "id", q.id);
    put(el, "left", leftText(q));
    const amt = part(el, "amount");
    amt.textContent = signed(q.amount);
    tint(amt, q.amount);
    const link = part(el, "player");
    link.textContent = q.player;
    link.setAttribute("aria-label", "查看" + gameName(q.game) + "玩家 " + q.player);
    link.addEventListener("click", () => openPlayer(q.game, q.player));
    put(el, "game", gameName(q.game));
    put(el, "by", q.requester_name || q.requester);
    put(el, "reason", q.reason);
    const own = q.requester === me.id;
    const approve = can("request.approve");
    const reject = can("request.reject");
    let why = "";
    if (q.state === "approving") {
      const s = stuck.find((x) => x.request === q.id);
      why = !s
        ? "核准了、正在記帳；原本的核准人用同一個編號重送就會完成。"
        : s.moved
          ? "遊戲換了位子或重開過，帳還沒有結果；" + (s.actor === me.id ? "要另一位核准人查過遊戲那邊的帳後結案。" : "在上面「卡住的調整」查帳結案。")
          : "核准的人停用了，帳還沒有結果；在上面「卡住的調整」接手完成。";
    } else if (expiredAt(q)) {
      why = "過了有效期限：沒有人決定，不會生效。";
    } else if (own) {
      why = "這是你提出的申請，不能自己決定，要另一位核准人決定。";
    } else if (!approve && !reject) {
      why = "等核准角色決定；你的角色不能核准。";
    }
    const n = part(el, "note");
    n.textContent = why;
    n.hidden = why === "";
    const decide = part(el, "decide");
    const actionable = q.state === "pending" && !expiredAt(q) && !own && (approve || reject);
    decide.hidden = !actionable;
    el.querySelector('[data-act="ask-approve"]').hidden = !approve;
    el.querySelector('[data-act="ask-reject"]').hidden = !reject;
    if (!actionable) {
      return el;
    }
    el.dataset.req = q.id;
    const confirm = part(el, "confirm");
    const input = part(el, "note-input");
    const err = part(el, "confirm-err");
    const go = el.querySelector('[data-act="confirm"]');
    const say = part(el, "msg");
    const ask = (kind, focus) => {
      const prior = decisions.get(q.id);
      const s = asking.get(q.id) || { kind, note: "" };
      s.kind = prior ? prior.kind : kind;
      asking.set(q.id, s);
      decide.hidden = true;
      confirm.hidden = false;
      go.classList.toggle("danger", s.kind === "reject");
      go.classList.toggle("primary", s.kind !== "reject");
      const credit = q.amount > 0;
      const base = "給 " + q.player + (credit ? " 補發 " : " 扣回 ") + plain(Math.abs(q.amount));
      if (s.kind === "approve") {
        put(el, "confirm-text", "確定核准？" + base + "。核准後不能撤回，要更正就另提一筆調整。");
        put(el, "note-label", "備註（選填，寫進稽核紀錄）");
        go.textContent = "確定核准";
        balanceLine(q, el);
      } else {
        put(el, "confirm-text", "駁回 " + shortId(q.id) + "：" + base + " 的申請。");
        put(el, "note-label", "駁回理由（必填，寫進稽核紀錄）");
        go.textContent = "確定駁回";
      }
      input.value = prior ? prior.note : s.note;
      input.disabled = !!prior;
      if (prior) {
        go.textContent = "用同一個編號再送一次";
      }
      err.hidden = true;
      if (focus) {
        input.focus();
      }
      syncLocks();
    };
    el.querySelector('[data-act="ask-approve"]').addEventListener("click", () => ask("approve", true));
    el.querySelector('[data-act="ask-reject"]').addEventListener("click", () => ask("reject", true));
    input.addEventListener("input", () => {
      const s = asking.get(q.id);
      if (s) {
        s.note = input.value;
      }
      err.hidden = true;
      input.setAttribute("aria-invalid", "false");
    });
    el.querySelector('[data-act="cancel"]').addEventListener("click", () => {
      const s = asking.get(q.id);
      asking.delete(q.id);
      decisions.delete(q.id);
      confirm.hidden = true;
      decide.hidden = false;
      syncLocks();
      note(say, "");
      el.querySelector('[data-act="' + (s && s.kind === "reject" ? "ask-reject" : "ask-approve") + '"]').focus();
    });
    go.addEventListener("click", async () => {
      const s = asking.get(q.id);
      if (!s || busy) {
        return;
      }
      let d = decisions.get(q.id);
      if (!d) {
        const problem = textProblem(input.value, s.kind === "reject", s.kind === "reject" ? "駁回理由" : "備註");
        if (problem) {
          err.textContent = problem;
          err.hidden = false;
          input.setAttribute("aria-invalid", "true");
          input.focus();
          return;
        }
        d = { id: newId(), kind: s.kind, note: input.value.trim() };
      }
      go.disabled = true;
      go.textContent = "送出中…";
      let r = null;
      try {
        r = await send("POST", d.kind, { id: d.id, request: q.id, note: d.note });
      } catch {
        r = null;
      }
      go.disabled = false;
      if (r && r.status === 401) {
        return;
      }
      const out = r && r.status === 200 && r.data ? r.data : null;
      const what = shortId(q.id) + "（" + q.player + " " + signed(q.amount) + "）";
      if (out && (out.outcome === "done" || out.outcome === "refused")) {
        decisions.delete(q.id);
        asking.delete(q.id);
        if (out.outcome === "done") {
          note(reqMsg, d.kind === "approve" ? "已核准 " + what + "，帳已記上。" : "已駁回 " + what + "。", "ok");
        } else {
          note(reqMsg, (d.kind === "approve" ? "沒有核准 " : "沒有駁回 ") + what + "：" + label(names.code, out.code) + "。");
        }
        await loadRequests(false);
        reqMsg.focus();
        if (player && player.player === q.player && player.game === q.game) {
          loadPlayer(q.game, q.player);
        }
        return;
      }
      if (out || unknown(r)) {
        decisions.set(q.id, d);
        input.disabled = true;
        go.textContent = "用同一個編號再送一次";
        note(say, (r ? "GM 服務或遊戲的帳沒有回應" : "連不上 GM 服務") + "，不確定有沒有生效。按「用同一個編號再送一次」重送同一個決定，服務保證不會做兩次。");
        return;
      }
      decisions.delete(q.id);
      go.textContent = d.kind === "approve" ? "確定核准" : "確定駁回";
      note(say, writeFail(r.status, r.data));
    });
    if (asking.has(q.id)) {
      ask(asking.get(q.id).kind, false);
    }
    return el;
  };

  // stuckCard 是一筆等人接手的指令。完成時會記的帳（給誰、多少、原因、誰提出）由伺服器一起給：
  // 直接調整是它自己的內容，核准是它核准的那筆申請；卡片只讀這一份，不從申請清單對（lessons L-1320）。
  const stuckCard = (rec) => {
    const el = clone("tpl-stuck");
    const what = rec.applies;
    putId(el, "id", rec.request || rec.command, rec.request ? "申請 " : "");
    put(el, "at", taipei(rec.at));
    const amt = part(el, "amount");
    amt.textContent = signed(what.amount);
    tint(amt, what.amount);
    const link = part(el, "player");
    link.textContent = what.player;
    link.setAttribute("aria-label", "查看" + gameName(what.game) + "玩家 " + what.player);
    link.addEventListener("click", () => openPlayer(what.game, what.player));
    put(el, "game", gameName(what.game));
    const who = rec.actor_name || rec.actor;
    put(el, "who", who + (rec.stuck ? "（已停用）" : "") + (rec.request ? "核准，" + (what.requester_name || what.requester) + "提出" : "直接調整"));
    put(el, "reason", what.reason);
    const give = "給 " + what.player + (what.amount > 0 ? " 補發 " : " 扣回 ") + plain(Math.abs(what.amount));
    put(el, "confirm-text", "照" + who + "的決定完成：" + give + "。稽核紀錄會寫是你接手的，完成後不能撤回。");
    put(
      el,
      "closeout-text",
      (rec.request ? "申請" + give + "，" + who + "核准的。" : who + "直接調整，" + give + "。") +
        "結案前會照原本的決定再送一次，遊戲收下了就照常完成；收不下才照你查到的寫結果。稽核紀錄會寫是你結案的與你的備註，完成後不能撤回。",
    );
    put(el, "closeout-game", gameName(what.game));
    put(el, "closeout-key", rec.effect);
    const decide = part(el, "decide");
    const confirm = part(el, "confirm");
    const closeout = part(el, "closeout");
    const say = part(el, "msg");
    const askBtn = el.querySelector('[data-act="ask"]');
    const closeBtn = el.querySelector('[data-act="close"]');
    const go = el.querySelector('[data-act="confirm"]');
    const closeGo = el.querySelector('[data-act="close-confirm"]');
    const found = [part(el, "found-applied"), part(el, "found-not")];
    for (const f of found) {
      f.name = "found-" + rec.command;
    }
    const closeNote = part(el, "closeout-note");
    const closeErr = part(el, "closeout-err");
    const line = what.player + " " + signed(what.amount);
    // 遊戲換了位子的只能查帳結案（重送與接手都會被擋）；自己寫下的決定由另一位核准人結案，這裡只說明。
    const own = rec.actor === me.id;
    const ways = (moved) => {
      part(el, "moved").hidden = !moved;
      part(el, "own").hidden = !(moved && own);
      decide.hidden = moved && own;
      askBtn.hidden = moved;
      closeBtn.hidden = !moved;
    };
    // 開著的步驟、選的結果與寫到一半的備註記在 holding：清單重讀重畫時照原樣擺回去。
    const hold = holding.get(rec.command) || {};
    holding.set(rec.command, hold);
    ways(rec.moved || hold.moved);
    // settled 是這一筆有結果了：寫在申請清單上方，重讀清單，卡片跟著消失。
    const settled = async (text, ok) => {
      holding.delete(rec.command);
      note(reqMsg, text, ok ? "ok" : undefined);
      confirm.hidden = true;
      closeout.hidden = true;
      await loadRequests(false);
      reqMsg.focus();
      if (player && player.player === what.player && player.game === what.game) {
        loadPlayer(what.game, what.player);
      }
    };
    askBtn.addEventListener("click", () => {
      hold.step = "takeover";
      decide.hidden = true;
      confirm.hidden = false;
      go.focus();
    });
    el.querySelector('[data-act="cancel"]').addEventListener("click", () => {
      hold.step = "";
      confirm.hidden = true;
      decide.hidden = false;
      note(say, "");
      askBtn.focus();
    });
    go.addEventListener("click", async () => {
      go.disabled = true;
      go.textContent = "送出中…";
      let r = null;
      try {
        r = await send("POST", "takeover", { command: rec.command });
      } catch {
        r = null;
      }
      go.disabled = false;
      go.textContent = "確定接手";
      if (r && r.status === 401) {
        return;
      }
      const out = r && r.status === 200 && r.data ? r.data : null;
      if (out) {
        await settled(out.outcome === "done" ? "已接手 " + line + "，帳已記上。" : "接手了 " + line + "，但套用時被拒：" + label(names.code, out.code) + "。帳沒有動，要補就重新提出。", out.outcome === "done");
        return;
      }
      if (unknown(r)) {
        note(say, (r ? "GM 服務或遊戲的帳沒有回應" : "連不上 GM 服務") + "，還沒有結果。可以再按一次，不會記兩次；一直沒有結果就要查遊戲那邊的帳。");
        return;
      }
      if (r.data && r.data.code === "target_changed") {
        confirm.hidden = true;
        hold.step = "";
        hold.moved = true;
        ways(true);
        note(say, "遊戲換了位子或重開過，接手完成不了；查過遊戲那邊的帳後結案。");
        closeBtn.focus();
        return;
      }
      note(say, r.data && r.data.code === "account_active" ? "原本的帳號還能用，讓他自己重送。" : r.status === 404 ? "這一筆已經有結果了，按「重新整理」。" : writeFail(r.status, r.data));
    });
    closeBtn.addEventListener("click", () => {
      hold.step = "closeout";
      decide.hidden = true;
      closeout.hidden = false;
      note(say, "");
      found[0].focus();
    });
    el.querySelector('[data-act="close-cancel"]').addEventListener("click", () => {
      hold.step = "";
      closeout.hidden = true;
      closeErr.hidden = true;
      decide.hidden = false;
      closeBtn.focus();
    });
    for (const f of found) {
      f.addEventListener("change", () => {
        hold.found = f.value;
        closeErr.hidden = true;
      });
    }
    closeNote.addEventListener("input", () => {
      hold.note = closeNote.value;
      closeErr.hidden = true;
    });
    closeGo.addEventListener("click", async () => {
      const pick = found.find((f) => f.checked);
      const text = closeNote.value.trim();
      const bad = !pick ? "先選遊戲的帳上有沒有這筆。" : text === "" ? "寫下查了哪裡、哪張工單。" : "";
      closeErr.textContent = bad;
      closeErr.hidden = bad === "";
      if (bad) {
        (pick ? closeNote : found[0]).focus();
        return;
      }
      closeGo.disabled = true;
      closeGo.textContent = "送出中…";
      let r = null;
      try {
        r = await send("POST", "closeout", { command: rec.command, found: pick.value, note: text });
      } catch {
        r = null;
      }
      closeGo.disabled = false;
      closeGo.textContent = "確定結案";
      if (r && r.status === 401) {
        return;
      }
      const out = r && r.status === 200 && r.data ? r.data : null;
      if (out && out.outcome === "done") {
        await settled(pick.value === "applied" ? "已結案 " + line + "：算生效，帳已記上。" : "重送完成了：遊戲收下了 " + line + "，帳已記上，不用查帳。", true);
        return;
      }
      if (out) {
        await settled(out.code === "not_applied" ? "已結案 " + line + "：算沒生效，帳沒有動。要補就重新提出。" : "重送時遊戲拒絕了 " + line + "：" + label(names.code, out.code) + "。帳沒有動，要補就重新提出。");
        return;
      }
      if (unknown(r)) {
        note(say, (r ? "GM 服務或遊戲的帳沒有回應" : "連不上 GM 服務") + "，還沒有結果。可以再按一次，不會記兩次。");
        return;
      }
      note(say, r.data && r.data.code === "account_active" ? "原本的帳號還能用、遊戲也沒換位子，讓他自己重送。" : r.status === 404 ? "這一筆已經有結果了，按「重新整理」。" : writeFail(r.status, r.data));
    });
    if (hold.step === "takeover") {
      decide.hidden = true;
      confirm.hidden = false;
    } else if (hold.step === "closeout") {
      decide.hidden = true;
      closeout.hidden = false;
      for (const f of found) {
        f.checked = f.value === hold.found;
      }
      closeNote.value = hold.note || "";
    }
    return el;
  };

  // loadStuck 讀停用的帳號留下的指令；只有能接手的人讀。讀不到就照上一次的，不擋申請清單。
  const loadStuck = async () => {
    if (!can("command.takeover")) {
      return;
    }
    try {
      const r = await send("GET", "audit/dangling");
      if (r.status === 200 && r.data) {
        stuck = (r.data.records || []).filter((rec) => rec.stuck || rec.moved);
      }
    } catch {
      // 連不上時申請清單自己會說
    }
  };
  const renderStuck = () => {
    stuckList.textContent = "";
    for (const id of holding.keys()) {
      if (!stuck.some((rec) => rec.command === id)) {
        holding.delete(id);
      }
    }
    for (const rec of stuck) {
      stuckList.append(stuckCard(rec));
    }
    stuckBox.hidden = stuck.length === 0;
  };

  // balanceLine 在核准的確認步驟補上玩家目前的餘額與核准後的餘額（看得到玩家的角色才讀）。
  const balanceLine = async (q, el) => {
    if (!can("player.view")) {
      return;
    }
    try {
      const r = await send("GET", "players/" + encodeURIComponent(q.game) + "/" + encodeURIComponent(q.player));
      if (r.status === 200 && r.data && el.isConnected) {
        const text = part(el, "confirm-text");
        const b = r.data.balance;
        text.textContent += "玩家目前餘額 " + plain(b) + "，核准後 " + plain(b + q.amount) + "。";
      }
    } catch {
      // 讀不到餘額就只顯示金額
    }
  };

  // loadRequests 讀申請清單。quiet 時（每 30 秒、送出調整後）只在沒有人正在填確認步驟時重畫清單，筆數一律更新。
  const loadRequests = async (quiet) => {
    if (!me || !can("request.view")) {
      return;
    }
    let r;
    try {
      r = await send("GET", "requests");
    } catch {
      if (!quiet) {
        note(reqMsg, offline);
      }
      return;
    }
    if (r.status === 401) {
      return;
    }
    if (r.status !== 200 || !r.data) {
      if (!quiet) {
        note(reqMsg, readFail(r.status));
      }
      return;
    }
    requests = r.data.requests || [];
    await loadStuck();
    if (!me) {
      return; // 讀的時候登出了
    }
    const typing = asking.size > 0 || [...holding.values()].some((h) => h.step) || reqList.contains(document.activeElement) || stuckList.contains(document.activeElement);
    if (quiet && typing) {
      renderCount();
      return;
    }
    renderStuck();
    renderRequests();
  };
  byId("req-refresh").addEventListener("click", () => {
    note(reqMsg, "");
    loadRequests(false);
  });
  reqMsg.tabIndex = -1;

  // ---- 稽核紀錄 ----
  const auditRows = byId("audit-rows");
  const auditMsg = byId("audit-msg");
  const auditEmpty = byId("audit-empty");
  const auditWrap = byId("audit-wrap");
  const page = 200;
  const shown = 500;
  let audit = { records: [], next: 0 };
  let auditBusy = false;

  // loadAudit 從上次讀到的地方往後讀到最新（每頁 200 筆，一次最多 50 頁），新的排在上面。
  const loadAudit = async () => {
    if (!me || !can("audit.view") || auditBusy) {
      return;
    }
    auditBusy = true;
    try {
      for (let i = 0; i < 50; i++) {
        let r;
        try {
          r = await send("GET", "audit?after=" + audit.next + "&limit=" + page);
        } catch {
          note(auditMsg, offline);
          return;
        }
        if (r.status === 401) {
          return;
        }
        if (r.status !== 200 || !r.data) {
          note(auditMsg, readFail(r.status));
          return;
        }
        const got = r.data.records || [];
        audit.records.push(...got);
        audit.next = r.data.next;
        if (got.length < page) {
          break;
        }
      }
      note(auditMsg, audit.records.length > shown ? "只列最新的 " + shown + " 筆。" : "", "info");
      renderAudit();
    } finally {
      auditBusy = false;
    }
  };

  // lookedUp 寫出查局紀錄查了什麼：一局的局號，或日期範圍（接續上一頁的另外註明）。
  const lookedUp = (rec) => {
    if (rec.match) {
      return "・查局 " + rec.match;
    }
    if (rec.from) {
      return "・查 " + rec.from + " 到 " + rec.to + (rec.before ? "，接續上一頁" : "");
    }
    return rec.before ? "・查最近七天，接續上一頁" : rec.action === "match.view" ? "・查最近七天" : "";
  };
  const renderAudit = () => {
    const seqs = new Map(); // 同一道指令的紀錄：要記帳的有「記帳中」與結果兩筆，互相標出來
    for (const rec of audit.records) {
      const list = seqs.get(rec.command) || [];
      list.push(rec.seq);
      seqs.set(rec.command, list);
    }
    auditRows.textContent = "";
    for (const rec of audit.records.slice(-shown).reverse()) {
      const tr = clone("tpl-audit");
      put(tr, "seq", String(rec.seq));
      put(tr, "at", taipei(rec.at));
      put(tr, "actor", rec.actor_name || rec.actor);
      put(tr, "roles", (rec.roles || []).map((r) => label(names.role, r)).join("、") + (rec.demo ? "・示範" : ""));
      put(tr, "action", label(names.action, rec.action));
      if (!rec.player && rec.request) {
        putId(tr, "target", rec.request, "申請 ");
      } else {
        put(tr, "target", rec.player || "");
      }
      put(tr, "amount", rec.amount ? signed(rec.amount) : "");
      put(tr, "reason", (rec.reason || "") + lookedUp(rec) + (rec.note ? "・查帳結案：" + rec.note : ""));
      let text = names.event[rec.event] || label(names.outcome, rec.outcome);
      if (rec.outcome === "refused") {
        text += "：" + label(names.code, rec.code);
      }
      const same = seqs.get(rec.command) || [];
      if (rec.outcome === "applying") {
        text += same.length < 2 ? "，還沒有結果" : "，結果在第 " + same[1] + " 筆";
      } else if (same.length === 2 && same[0] !== rec.seq) {
        text += "（接續第 " + same[0] + " 筆）";
      }
      const out = part(tr, "outcome");
      out.textContent = text;
      if (rec.outcome) {
        out.dataset.outcome = rec.outcome;
      }
      auditRows.append(tr);
    }
    const none = audit.records.length === 0;
    auditEmpty.hidden = !none;
    auditWrap.hidden = none;
  };
  byId("audit-refresh").addEventListener("click", loadAudit);

  // ---- 開頁 ----
  const start = async () => {
    try {
      const { status, data } = await call("GET", "info", "");
      if (status === 200 && data) {
        games = data.games || [];
        fillGames();
        if (hasForm) {
          signinMore.hidden = !data.sign_in;
        }
        if (!hasDemo && !data.sign_in) {
          entryHeadline = "正式帳號還沒開放";
          headline.textContent = entryHeadline;
        }
      }
      // 只正式的一份沒有示範人物：不去拿（拿了也是 404）
      if (hasDemo) {
        const r = await call("GET", "demo/personas", "");
        if (r.status === 200 && Array.isArray(r.data)) {
          personas = r.data;
          renderPersonas();
        } else {
          note(demoMsg, demoFail(r.status));
        }
      }
    } catch {
      showSignIn(offline);
      return;
    }
    const s = saved();
    if (!s) {
      return;
    }
    session = s;
    try {
      const { status, data } = await call("GET", "me", s.token);
      if (status === 200 && data) {
        enterBench(data);
        return;
      }
      if (status === 401) {
        expire();
        return;
      }
      session = null;
      showSignIn(failText(status));
    } catch {
      session = null;
      showSignIn(offline);
    }
  };

  start();
})();
