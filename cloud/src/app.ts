// The live-view web app (client/SPEC.md §3.1), served from the Worker at "/" behind Access.
// One page, no build step, no framework — talks only to the §4 client API, same origin so the
// Access session cookie rides along. "Watch" wakes the camera (POST /v1/devices/{id}/wake) and
// polls the near-live snapshot (GET /v1/live/frame); a recent-visits strip uses GET /v1/events and
// opens each visit's video clip, or its photo, in a viewer.
export const APP_HTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
<meta name="color-scheme" content="light dark" />
<title>Feeder Live</title>
<style>
  :root {
    --bg: #f6f7f5; --panel: #fff; --ink: #1a1c1a; --muted: #5c635c; --line: #e3e6e1;
    --accent: #2f7d4f; --accent-ink: #fff; --live: #2f7d4f; --warn: #b4690e; --off: #8a8f88;
    --shadow: 0 1px 3px rgba(0,0,0,.08), 0 8px 24px rgba(0,0,0,.06);
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #14161a; --panel: #1d2026; --ink: #e9ece9; --muted: #9aa29a; --line: #2b2f36;
      --accent: #4bbd77; --accent-ink: #06120a; --live: #4bbd77; --warn: #e0a24a; --off: #6b716a;
      --shadow: 0 1px 3px rgba(0,0,0,.4), 0 10px 30px rgba(0,0,0,.35);
    }
  }
  * { box-sizing: border-box; }
  [hidden] { display: none !important; }
  body {
    margin: 0; background: var(--bg); color: var(--ink);
    font: 15px/1.5 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
    padding: max(16px, env(safe-area-inset-top)) 16px 32px;
  }
  .wrap { max-width: 760px; margin: 0 auto; }
  header { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; margin-bottom: 14px; }
  h1 { font-size: 20px; margin: 0; letter-spacing: -.01em; }
  .sub { color: var(--muted); font-size: 13px; }
  .status { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 14px; }
  .pill {
    display: inline-flex; align-items: center; gap: 6px; padding: 5px 11px; border-radius: 999px;
    background: var(--panel); border: 1px solid var(--line); font-size: 13px; color: var(--muted);
  }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--off); }
  .dot.on { background: var(--live); } .dot.warn { background: var(--warn); }
  .stage {
    position: relative; aspect-ratio: 16 / 9; background: #000; border-radius: 14px;
    overflow: hidden; box-shadow: var(--shadow); border: 1px solid var(--line);
  }
  .stage img { width: 100%; height: 100%; object-fit: contain; display: block; }
  .overlay {
    position: absolute; inset: 0; display: grid; place-content: center; text-align: center;
    color: #cfd4cd; gap: 6px; padding: 24px; background: radial-gradient(60% 60% at 50% 45%, #1c1f22, #000);
  }
  .overlay.hidden { display: none; }
  .overlay .big { font-size: 15px; color: #e9ece9; }
  .badge {
    position: absolute; left: 10px; top: 10px; display: none; align-items: center; gap: 6px;
    padding: 4px 9px; border-radius: 999px; background: rgba(0,0,0,.55); color: #fff; font-size: 12px;
    backdrop-filter: blur(4px);
  }
  .badge.show { display: inline-flex; }
  .badge .dot { background: #ff4d4d; animation: pulse 1.4s infinite; }
  @keyframes pulse { 0%,100% { opacity: 1; } 50% { opacity: .3; } }
  .controls { display: flex; gap: 10px; align-items: center; margin: 14px 0 8px; }
  button {
    font: inherit; font-weight: 600; cursor: pointer; border-radius: 11px; padding: 11px 18px;
    border: 1px solid var(--line); background: var(--panel); color: var(--ink);
  }
  button.primary { background: var(--accent); color: var(--accent-ink); border-color: transparent; }
  button:disabled { opacity: .5; cursor: default; }
  button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .hint { color: var(--muted); font-size: 13px; }
  h2 { font-size: 14px; color: var(--muted); font-weight: 600; margin: 26px 0 10px; text-transform: uppercase; letter-spacing: .04em; }
  .strip { display: flex; gap: 10px; overflow-x: auto; padding-bottom: 6px; scroll-snap-type: x proximity; }
  .card { flex: 0 0 auto; width: 132px; scroll-snap-align: start; text-decoration: none; color: inherit; }
  .card .thumb { width: 132px; height: 88px; border-radius: 10px; object-fit: cover; background: var(--line); display: block; border: 1px solid var(--line); }
  .card .cap { font-size: 12px; margin-top: 5px; color: var(--ink); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .card .cap small { color: var(--muted); }
  button.card { padding: 0; border: 0; background: none; border-radius: 10px; font-weight: 400; text-align: left; }
  .card .pic { position: relative; display: block; }
  .card .play {
    position: absolute; right: 6px; bottom: 6px; display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px; border-radius: 999px; background: rgba(0,0,0,.65); color: #fff; font-size: 11px; font-weight: 600;
  }
  .play::before { content: ""; border-left: 7px solid #fff; border-top: 4px solid transparent; border-bottom: 4px solid transparent; }
  .bars { display: inline-flex; align-items: flex-end; gap: 2px; height: 12px; }
  .bars i { width: 3px; background: var(--line); border-radius: 1px; }
  .bars i:nth-child(1) { height: 4px; } .bars i:nth-child(2) { height: 7px; }
  .bars i:nth-child(3) { height: 9px; } .bars i:nth-child(4) { height: 12px; }
  .bars i.lit { background: var(--live); } .bars.weak i.lit { background: var(--warn); }
  dialog {
    width: min(920px, calc(100vw - 24px)); max-width: none; padding: 0; border: 1px solid var(--line);
    border-radius: 14px; background: var(--panel); color: var(--ink); overflow: hidden;
  }
  dialog::backdrop { background: rgba(0,0,0,.7); }
  .vmedia { background: #000; aspect-ratio: 16 / 9; max-height: 75vh; width: 100%; }
  .vmedia video, .vmedia img { width: 100%; height: 100%; object-fit: contain; display: block; }
  .vbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding: 12px 14px; }
  .vbar .acts { display: flex; gap: 8px; }
  .vbar button { padding: 8px 14px; }
  .empty { color: var(--muted); font-size: 13px; }
  @media (prefers-reduced-motion: reduce) { .badge .dot { animation: none; } }
</style>
</head>
<body>
<div class="wrap">
  <header>
    <div>
      <h1>Feeder&nbsp;Live</h1>
      <div class="sub" id="deviceName">feeder-01</div>
    </div>
    <div class="sub" id="clock"></div>
  </header>

  <div class="status" id="status">
    <span class="pill"><span class="dot" id="connDot"></span><span id="connText">checking…</span></span>
    <span class="pill" id="battPill" hidden><span>🔋</span><span id="battText"></span></span>
    <span class="pill" id="wifiPill" hidden><span class="bars" id="wifiBars" aria-hidden="true"><i></i><i></i><i></i><i></i></span><span id="wifiText"></span></span>
    <span class="pill" id="seenPill" hidden><span id="seenText"></span></span>
  </div>

  <div class="stage">
    <div class="badge" id="liveBadge"><span class="dot"></span>LIVE</div>
    <img id="frame" alt="Live view from the feeder camera" hidden />
    <div class="overlay" id="overlay">
      <div class="big" id="ovTitle">Camera is asleep</div>
      <div id="ovBody">Tap <strong>Watch</strong> to wake it and start a near-live view.</div>
    </div>
  </div>

  <div class="controls">
    <button class="primary" id="watchBtn">Watch</button>
    <span class="hint" id="watchHint">~1 frame/sec while watching · keeps the camera awake</span>
  </div>

  <h2>Recent visits</h2>
  <div class="strip" id="strip"><span class="empty">Loading…</span></div>
</div>

<dialog id="viewer" aria-labelledby="vTitle">
  <div class="vmedia" id="vMedia"></div>
  <div class="vbar">
    <div><strong id="vTitle"></strong><div class="sub" id="vWhen"></div></div>
    <div class="acts">
      <button id="vSwap" hidden></button>
      <button id="vClose">Close</button>
    </div>
  </div>
</dialog>

<script>
(function () {
  "use strict";
  var DEVICE = new URLSearchParams(location.search).get("device") || "feeder-01";
  var FRAME_MS = 1000;      // poll the live frame ~1/sec
  var STATUS_MS = 5000;     // refresh status every 5s
  var REWAKE_MS = 45000;    // extend the wake before its 120s window lapses
  var WAKE_TTL = 120;

  var $ = function (id) { return document.getElementById(id); };
  var watching = false, frameUrl = null;
  var frameTimer = null, statusTimer = null, rewakeTimer = null;

  $("deviceName").textContent = DEVICE;

  function api(path, opts) {
    return fetch(path, Object.assign({ credentials: "same-origin" }, opts || {}));
  }
  function fmtAgo(ms) {
    if (ms == null) return "";
    var s = Math.round(ms / 1000);
    if (s < 60) return s + "s ago";
    var m = Math.round(s / 60);
    if (m < 60) return m + "m ago";
    return Math.round(m / 60) + "h ago";
  }

  // ---- status -------------------------------------------------------------
  function setConn(state, text) {
    $("connDot").className = "dot" + (state === "on" ? " on" : state === "warn" ? " warn" : "");
    $("connText").textContent = text;
  }
  function loadStatus() {
    api("/v1/devices/" + encodeURIComponent(DEVICE) + "/link").then(function (r) {
      return r.ok ? r.json() : null;
    }).then(function (s) {
      if (!s) { setConn("off", "status unavailable"); return; }
      if (s.connected) setConn("on", "awake · linked");
      else setConn("off", "asleep");
      if (s.lastSeenMs) { $("seenPill").hidden = false; $("seenText").textContent = "seen " + fmtAgo(Date.now() - s.lastSeenMs); }
    }).catch(function () { setConn("off", "offline"); });

    api("/v1/devices").then(function (r) { return r.ok ? r.json() : null; }).then(function (d) {
      if (!d || !d.devices) return;
      var dev = d.devices.filter(function (x) { return x.device_id === DEVICE; })[0] || d.devices[0];
      if (dev && dev.battery_mv != null) {
        $("battPill").hidden = false;
        $("battText").textContent = (dev.battery_mv / 1000).toFixed(2) + " V" + (dev.charging ? " ⚡" : "");
      }
      if (dev) showWifi(dev.rssi);
    }).catch(function () {});
  }

  // Signal at the camera's last check-in, in dBm: nearer to 0 is stronger.
  function showWifi(rssi) {
    $("wifiPill").hidden = !(rssi < 0);
    if (!(rssi < 0)) return;
    var n = rssi >= -55 ? 4 : rssi >= -67 ? 3 : rssi >= -75 ? 2 : 1;
    var word = ["", "weak", "fair", "good", "excellent"][n];
    var bars = $("wifiBars");
    bars.className = "bars" + (n <= 2 ? " weak" : "");
    for (var i = 0; i < 4; i++) bars.children[i].className = i < n ? "lit" : "";
    $("wifiText").textContent = "Wi-Fi " + word;
    $("wifiPill").title = rssi + " dBm at the last check-in";
  }

  // ---- live frames --------------------------------------------------------
  function showOverlay(title, body) {
    $("overlay").classList.remove("hidden");
    $("ovTitle").textContent = title;
    $("ovBody").innerHTML = body;
    $("liveBadge").classList.remove("show");
  }
  function showFrame(blob, ageMs) {
    var url = URL.createObjectURL(blob);
    var img = $("frame");
    img.hidden = false;
    img.src = url;
    if (frameUrl) URL.revokeObjectURL(frameUrl);
    frameUrl = url;
    $("overlay").classList.add("hidden");
    $("liveBadge").classList.toggle("show", ageMs == null || ageMs < 8000);
  }
  function pollFrame() {
    api("/v1/live/frame?device=" + encodeURIComponent(DEVICE)).then(function (r) {
      if (r.status === 204) {
        if (watching) showOverlay("Waking the camera…", "Waiting for the first frame.");
        return null;
      }
      if (!r.ok) return null;
      var age = Number(r.headers.get("x-frame-age-ms"));
      return r.blob().then(function (b) { showFrame(b, isNaN(age) ? null : age); });
    }).catch(function () {});
  }

  // ---- wake / watch -------------------------------------------------------
  function sendWake() {
    return api("/v1/devices/" + encodeURIComponent(DEVICE) + "/wake", {
      method: "POST", headers: { "content-type": "application/json" },
      body: JSON.stringify({ reason: "watch", ttlS: WAKE_TTL })
    }).catch(function () {});
  }
  function startWatching() {
    watching = true;
    $("watchBtn").textContent = "Stop";
    $("watchBtn").classList.remove("primary");
    $("watchHint").textContent = "Watching · the camera stays awake";
    showOverlay("Waking the camera…", "Sending a wake request.");
    sendWake();
    pollFrame();
    frameTimer = setInterval(pollFrame, FRAME_MS);
    rewakeTimer = setInterval(sendWake, REWAKE_MS);
  }
  function stopWatching() {
    watching = false;
    $("watchBtn").textContent = "Watch";
    $("watchBtn").classList.add("primary");
    $("watchHint").textContent = "~1 frame/sec while watching · keeps the camera awake";
    clearInterval(frameTimer); clearInterval(rewakeTimer);
    $("liveBadge").classList.remove("show");
    showOverlay("Paused", "Tap <strong>Watch</strong> to wake the camera again. It will sleep shortly.");
  }
  $("watchBtn").addEventListener("click", function () { watching ? stopWatching() : startWatching(); });
  document.addEventListener("visibilitychange", function () {
    if (document.hidden && watching) stopWatching(); // don't hold the camera awake in a hidden tab
  });

  // ---- recent visits ------------------------------------------------------
  function loadRecent() {
    api("/v1/events?device=" + encodeURIComponent(DEVICE) + "&limit=12").then(function (r) {
      return r.ok ? r.json() : null;
    }).then(function (d) {
      var strip = $("strip");
      if (!d || !d.items || !d.items.length) { strip.innerHTML = '<span class="empty">No visits yet.</span>'; return; }
      strip.innerHTML = "";
      d.items.forEach(function (v) {
        var a = document.createElement("button");
        a.className = "card";
        var media = v.media || {};
        var sp = (v.id && v.id.species && v.id.species[0]) ? v.id.species[0].commonName : null;
        var when = new Date(v.startedAt);
        var cap = sp || (v.id && v.id.status === "no_bird" ? "No bird" : "Unidentified");
        var at = when.toLocaleString([], { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
        a.innerHTML = '<span class="pic"><img class="thumb" loading="lazy" alt="" src="' +
          (media.thumbUrl || media.stillUrl || "") + '">' + (media.clipUrl ? '<span class="play">Video</span>' : "") +
          '</span><div class="cap">' + escapeHtml(cap) + '<br><small>' + at + '</small></div>';
        a.addEventListener("click", function () { openVisit(cap, at, media); });
        strip.appendChild(a);
      });
    }).catch(function () { $("strip").innerHTML = '<span class="empty">Could not load visits.</span>'; });
  }
  // ---- visit viewer: the clip if there is one, else the photo -------------
  function openVisit(title, at, media) {
    var showing = media.clipUrl ? "clip" : "photo";
    function render() {
      var el;
      if (showing === "clip") {
        el = document.createElement("video");
        el.controls = true; el.playsInline = true;
        if (media.stillUrl) el.poster = media.stillUrl;
        el.onerror = function () { if (el.isConnected) $("vWhen").textContent = at + " · the video could not be played"; };
        el.src = media.clipUrl;
        el.play().catch(function (e) { // the browser may refuse to start with sound
          if (e.name === "NotAllowedError") { el.muted = true; el.play().catch(function () {}); }
        });
      } else {
        el = document.createElement("img");
        el.alt = title + ", " + at;
        el.src = media.stillUrl || media.thumbUrl || "";
      }
      $("vMedia").replaceChildren(el);
      $("vWhen").textContent = at;
      $("vSwap").hidden = !(media.clipUrl && media.stillUrl);
      $("vSwap").textContent = showing === "clip" ? "Show photo" : "Show video";
    }
    $("vTitle").textContent = title;
    $("vSwap").onclick = function () { showing = showing === "clip" ? "photo" : "clip"; render(); };
    render();
    $("viewer").showModal();
  }
  $("vClose").addEventListener("click", function () { $("viewer").close(); });
  $("viewer").addEventListener("click", function (e) { if (e.target === this) this.close(); }); // the backdrop
  $("viewer").addEventListener("close", function () { $("vMedia").replaceChildren(); }); // stops the download

  function escapeHtml(s) { var d = document.createElement("div"); d.textContent = s; return d.innerHTML; }

  // ---- boot ---------------------------------------------------------------
  function tickClock() { $("clock").textContent = new Date().toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); }
  tickClock(); setInterval(tickClock, 30000);
  loadStatus(); statusTimer = setInterval(loadStatus, STATUS_MS);
  pollFrame(); // show the last frame if one is still fresh
  loadRecent();
})();
</script>
</body>
</html>`;
