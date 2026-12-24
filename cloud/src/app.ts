// The web app (client/SPEC.md §3.1), served from the Worker at "/" behind Access.
// One page, no build step, no framework — talks only to the §4 client API, same origin so the
// Access session cookie rides along. Two views: Live ("Watch" wakes the camera and polls the
// near-live frame) and Gallery (#gallery: filter, keep and delete visits). Colors, type and spacing
// follow the "PerchCam" Stitch design. No backslashes or backticks in here: it is a template literal.
export const APP_HTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
<meta name="color-scheme" content="light" />
<meta name="theme-color" content="#ffffff" />
<title>PerchCam</title>
<link rel="icon" href="/favicon.ico" sizes="16x16 32x32 48x48" />
<link rel="icon" href="/favicon.png" type="image/png" sizes="192x192" />
<link rel="apple-touch-icon" href="/apple-touch-icon.png" />
<link rel="manifest" href="/manifest.webmanifest" crossorigin="use-credentials" />
<meta name="apple-mobile-web-app-capable" content="yes" />
<meta name="mobile-web-app-capable" content="yes" />
<link rel="preconnect" href="https://fonts.googleapis.com" />
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin />
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=JetBrains+Mono:wght@500&family=Karla:wght@400;700&family=Source+Serif+4:wght@600&display=swap" />
<style>
  :root {
    --primary: #023727; --on-primary: #fff; --primary-container: #1f4e3d;
    --secondary: #994703;
    --stage: #172b24; --on-stage: #f4fff8; --stage-muted: #a0d1bb;
    --success: #1f7a4c; --success-container: #d9f2e4; --on-success-container: #0b3d24;
    --warning: #b45309; --live: #dc2626;
    --error: #ba1a1a; --error-container: #ffdad6; --on-error-container: #93000a;
    --surface: #f0fcf5; --sheet: #fff; --low: #eaf7ef; --container: #e4f1e9;
    --ink: #131e19; --ink-2: #414944; --outline: #717974; --line: #c0c8c3;
    --serif: "Source Serif 4", Georgia, serif;
    --sans: Karla, system-ui, sans-serif;
    --mono: "JetBrains Mono", ui-monospace, Menlo, monospace;
    --fast: 120ms ease-out;
  }
  * { box-sizing: border-box; }
  [hidden] { display: none !important; }
  body { margin: 0; background: var(--surface); color: var(--ink); font: 400 14px/20px var(--sans); }
  h1, h2, h3, p { margin: 0; }
  button, a { font: inherit; color: inherit; }
  button { cursor: pointer; border: 0; background: none; padding: 0; }
  button:disabled { opacity: .5; cursor: default; }
  :focus-visible { outline: 2px solid var(--primary); outline-offset: 2px; }
  .icon { width: 18px; height: 18px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.9; stroke-linecap: round; stroke-linejoin: round; }
  .icon.s { width: 15px; height: 15px; }
  .wrap { max-width: 1200px; margin: 0 auto; padding: 0 max(24px, env(safe-area-inset-right)) 0 max(24px, env(safe-area-inset-left)); }
  .mono { font: 500 12px/16px var(--mono); letter-spacing: .2px; font-variant-numeric: tabular-nums; color: var(--ink-2); }
  .label { font: 700 12px/14px var(--sans); letter-spacing: .8px; text-transform: uppercase; }
  .row { display: flex; align-items: center; gap: 8px; }
  .between { justify-content: space-between; }
  .wraps { flex-wrap: wrap; }
  .desk { display: revert; } .phone { display: none !important; }

  /* header */
  header.top { background: var(--sheet); border-bottom: 1px solid var(--line); padding-top: env(safe-area-inset-top); }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding-top: 16px; padding-bottom: 16px; }
  .brand { display: flex; align-items: center; gap: 16px; }
  .emblem { width: 44px; height: 44px; border-radius: 50%; flex: none; box-shadow: 0 0 0 1px var(--line); }
  .brand strong { display: block; font: 600 22px/28px var(--serif); }
  .seg { display: inline-flex; gap: 4px; padding: 4px; border-radius: 999px; background: var(--container); border: 1px solid var(--line); }
  .seg > * {
    display: inline-flex; align-items: center; gap: 4px; min-height: 36px; padding: 4px 16px; border-radius: 999px; text-decoration: none;
    font: 700 13px/16px var(--sans); letter-spacing: .6px; text-transform: uppercase; color: var(--ink-2); transition: background-color var(--fast), color var(--fast);
  }
  nav.seg > * { padding: 4px 24px; }
  .seg > :hover { color: var(--ink); }
  .seg > [aria-current="page"], .seg > [aria-pressed="true"] { background: var(--primary); color: #fff; }
  .util { display: flex; align-items: center; gap: 16px; }
  .btn {
    display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 40px; padding: 4px 16px; border-radius: 999px;
    background: var(--sheet); border: 1px solid var(--line); font: 700 13px/16px var(--sans); letter-spacing: .6px; text-transform: uppercase;
    transition: background-color var(--fast);
  }
  .btn:hover:not(:disabled) { background: var(--low); }
  .telemetry { background: var(--low); border-top: 1px solid var(--line); }
  .telemetry .wrap { display: flex; gap: 8px; padding-top: 8px; padding-bottom: 8px; overflow-x: auto; scrollbar-width: none; }
  .pill {
    flex: none; display: inline-flex; align-items: center; gap: 6px; min-height: 32px; padding: 4px 16px; border-radius: 999px;
    background: var(--sheet); border: 1px solid var(--line); color: var(--ink);
  }
  .pill .icon { color: var(--success); } .pill.warn .icon { color: var(--warning); }
  .pill.quiet, .pill.quiet .icon { color: var(--ink-2); }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--outline); flex: none; }
  .dot.on { background: var(--success); }

  main.wrap { padding-top: 24px; padding-bottom: max(40px, env(safe-area-inset-bottom)); }
  .display { font: 600 40px/46px var(--serif); letter-spacing: -.5px; text-wrap: balance; }

  /* live view */
  .hero { display: grid; grid-template-columns: 2fr 1fr; gap: 24px; }
  .stage { min-width: 0; background: var(--stage); color: var(--on-stage); border: 1px solid var(--primary-container); border-radius: 16px; padding: 16px; display: flex; flex-direction: column; gap: 16px; }
  .stage .mono, .stage .hint { color: var(--stage-muted); }
  .stage :focus-visible, dialog :focus-visible { outline-color: var(--on-stage); }
  .finder { position: relative; aspect-ratio: 16 / 9; border-radius: 12px; overflow: hidden; border: 1px solid rgba(160,209,187,.3); }
  .finder > img, .finder > canvas { width: 100%; height: 100%; object-fit: contain; display: block; }
  .finder::after { /* corner brackets */
    content: ""; position: absolute; inset: 10px; pointer-events: none; opacity: .8;
    --b: var(--on-stage); --w: 20px; --t: 2px;
    background:
      linear-gradient(var(--b) 0 0) 0 0 / var(--w) var(--t), linear-gradient(var(--b) 0 0) 0 0 / var(--t) var(--w),
      linear-gradient(var(--b) 0 0) 100% 0 / var(--w) var(--t), linear-gradient(var(--b) 0 0) 100% 0 / var(--t) var(--w),
      linear-gradient(var(--b) 0 0) 0 100% / var(--w) var(--t), linear-gradient(var(--b) 0 0) 0 100% / var(--t) var(--w),
      linear-gradient(var(--b) 0 0) 100% 100% / var(--w) var(--t), linear-gradient(var(--b) 0 0) 100% 100% / var(--t) var(--w);
    background-repeat: no-repeat;
  }
  .overlay { position: absolute; inset: 0; display: grid; place-content: center; justify-items: center; gap: 6px; padding: 28px; text-align: center; color: var(--stage-muted); background: var(--stage); }
  .overlay .mascot { width: min(210px, 42%); height: auto; margin-bottom: 6px; }
  .overlay strong { font: 600 22px/28px var(--serif); color: var(--on-stage); }
  /* top right: the camera prints its own clock into the top left of the picture */
  .livetag { position: absolute; top: 18px; right: 18px; display: inline-flex; align-items: center; gap: 6px; padding: 5px 10px; border-radius: 999px; background: var(--live); color: #fff; }
  .livetag i { width: 8px; height: 8px; border-radius: 50%; background: #fff; animation: pulse 1.6s infinite; }
  @keyframes pulse { 50% { opacity: .35; } }
  .stale { position: absolute; right: 18px; bottom: 18px; padding: 4px 12px; border-radius: 999px; background: rgba(23,43,36,.88); border: 1px solid rgba(160,209,187,.4); }
  .stage .stale { color: var(--on-stage); }
  .finder > [hidden] { display: none; }
  .controls { flex-wrap: wrap; gap: 8px; } .controls .watch { margin-right: auto; } .controls .btn { white-space: nowrap; }
  .controls .hint { order: 3; flex: 0 0 100%; }
  .watch { min-height: 44px; padding: 8px 24px; border-color: transparent; background: var(--success); color: #fff; }
  .watch:hover:not(:disabled) { background: var(--primary-container); }
  .snap { background: var(--primary-container); color: var(--on-stage); border-color: rgba(160,209,187,.4); font-size: 12px; }
  .snap:hover:not(:disabled) { background: var(--primary); }
  .btn.snap[aria-pressed="true"], .btn.snap[aria-pressed="true"]:hover { background: var(--on-stage); color: var(--stage); }

  .noises { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 24px; padding-top: 16px; border-top: 1px solid rgba(160,209,187,.3); }
  .noises .hint { flex: 1 1 100%; }
  .noises .row { flex-wrap: wrap; } .noises .btn.snap { min-height: 44px; }
  .stage .seg { background: transparent; border-color: rgba(160,209,187,.4); }
  .stage .seg > * { color: var(--stage-muted); } .stage .seg > :hover { color: var(--on-stage); }
  .stage .seg > [aria-pressed="true"] { background: var(--on-stage); color: var(--stage); }

  .journal { display: flex; flex-direction: column; min-width: 0; }
  .tab { align-self: flex-start; display: inline-flex; align-items: center; gap: 6px; padding: 5px 16px; margin-bottom: -1px; position: relative; background: var(--sheet); border: 1px solid var(--line); border-bottom: 0; border-radius: 12px 12px 0 0; color: var(--secondary); }
  .sheet { flex: 1; display: flex; flex-direction: column; gap: 16px; padding: 24px; background: var(--sheet); border: 1px solid var(--line); border-radius: 0 16px 16px 16px; }
  .sheet h2, .h-md { font: 600 22px/28px var(--serif); }
  .stats { display: grid; grid-template-columns: repeat(3, 1fr); padding: 8px; border-radius: 12px; background: var(--low); border: 1px solid var(--line); text-align: center; }
  .stats div + div { border-left: 1px solid var(--line); }
  .stats b { display: block; font: 600 22px/28px var(--serif); font-variant-numeric: tabular-nums; }
  .stats .label { color: var(--ink-2); }
  .sight { width: 100%; display: flex; align-items: center; gap: 16px; padding: 8px; border-radius: 12px; background: var(--low); border: 1px solid var(--line); text-align: left; }
  .sight + .sight { margin-top: 8px; }
  .sight:hover, .card:hover { border-color: var(--primary); }
  .sight img { width: 80px; height: 56px; object-fit: cover; border-radius: 6px; flex: none; background: var(--stage); }
  .name { font: 700 15px/20px var(--sans); }
  .sheet footer { margin-top: auto; padding-top: 16px; border-top: 1px solid var(--line); }
  .more { display: inline-flex; align-items: center; gap: 4px; color: var(--primary); text-decoration: none; }
  .more:hover { text-decoration: underline; }
  .empty { color: var(--ink-2); padding: 8px 0; }
  .nobody { display: grid; justify-items: center; gap: 8px; padding: 12px 0; text-align: center; }
  .nobody img { width: 150px; height: auto; }

  section.recent { margin-top: 40px; }
  .batt { margin-top: 16px; padding: 24px; background: var(--sheet); border: 1px solid var(--line); border-radius: 16px; }
  .batt .now { font: 600 22px/28px var(--serif); } .batt .now + p { color: var(--ink-2); }
  .plot { position: relative; height: 220px; margin-top: 16px; transition: opacity var(--fast); touch-action: pan-y; }
  .plot.busy { opacity: .5; }
  .plot svg { display: block; width: 100%; height: 100%; overflow: visible; }
  .plot text { font: 500 11px/1 var(--mono); fill: var(--ink-2); }
  .plot .grid0 { stroke: var(--container); } .plot .hair { stroke: var(--outline); }
  .plot .power { fill: #fdecd2; }
  .plot .volt { fill: none; stroke: var(--success); stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
  .plot .pt { fill: var(--success); stroke: var(--sheet); stroke-width: 2; }
  .tip { position: absolute; top: 0; padding: 8px 12px; border-radius: 8px; background: var(--sheet); border: 1px solid var(--line); box-shadow: 0 2px 8px rgba(19,30,25,.12); pointer-events: none; white-space: nowrap; }
  .tip b { display: block; font: 700 15px/20px var(--sans); } .tip span { display: block; color: var(--ink-2); }
  .battkey { display: inline-flex; align-items: center; gap: 6px; color: var(--ink-2); }
  .battkey i { width: 14px; height: 14px; border-radius: 3px; background: #fdecd2; border: 1px solid var(--line); }
  .batt details { margin-top: 12px; } .batt summary { cursor: pointer; color: var(--primary); font-weight: 700; }
  .batt .rows { max-height: 260px; overflow: auto; margin-top: 8px; }
  .batt table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
  .batt th, .batt td { padding: 6px 8px; text-align: left; border-bottom: 1px solid var(--container); }
  .h-lg { font: 600 28px/34px var(--serif); letter-spacing: -.25px; }
  .chip {
    flex: none; display: inline-flex; align-items: center; gap: 4px; min-height: 36px; padding: 4px 16px; border-radius: 999px;
    background: var(--sheet); border: 1px solid var(--line); color: var(--ink-2); transition: background-color var(--fast), color var(--fast);
  }
  .chip:hover { background: var(--low); }
  .chip[aria-pressed="true"] { background: var(--primary); border-color: var(--primary); color: #fff; }
  .strip { display: grid; grid-auto-flow: column; grid-auto-columns: calc((100% - 64px) / 5); gap: 16px; margin-top: 16px; padding-bottom: 8px; overflow-x: auto; scroll-snap-type: x proximity; scrollbar-width: thin; }
  .card { min-width: 0; display: flex; flex-direction: column; background: var(--sheet); border: 1px solid var(--line); border-radius: 16px; overflow: hidden; text-align: left; transition: border-color var(--fast); }
  .strip .card { scroll-snap-align: start; }
  .strip .card:focus-visible, .pic:focus-visible { outline-offset: -3px; }
  .pic { position: relative; display: block; width: 100%; aspect-ratio: 16 / 9; background: var(--stage); }
  .pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .tag { position: absolute; display: inline-flex; align-items: center; gap: 4px; padding: 4px 8px; border-radius: 999px; background: rgba(23,43,36,.88); color: var(--on-stage); }
  .tag.br { right: 10px; bottom: 10px; } .tag.tl { left: 10px; top: 10px; }
  .txt { display: flex; flex-direction: column; gap: 4px; padding: 14px 16px; }
  .none { color: var(--ink-2); }

  /* gallery */
  .filters { margin-top: 24px; padding-bottom: 16px; border-bottom: 1px solid var(--line); gap: 16px; }
  .grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 24px; margin-top: 24px; }
  .grid .txt { flex: 1; gap: 12px; padding: 16px; }
  .grid h2 { font: 600 22px/28px var(--serif); overflow-wrap: anywhere; }
  .state { flex: none; padding: 4px 8px; border-radius: 999px; background: var(--low); }
  .state.kept { background: var(--success-container); color: var(--on-success-container); }
  .grid .txt > .row { align-items: flex-start; }
  .acts { margin-top: auto; padding-top: 8px; border-top: 1px solid var(--line); display: flex; justify-content: space-between; gap: 8px; }
  .acts .chip { color: var(--ink); background: var(--low); }
  .acts .chip[aria-pressed="true"] { color: #fff; background: var(--primary); }
  .acts .chip[aria-pressed="true"] .icon { fill: currentColor; }
  .acts .chip, .del { padding-left: 12px; padding-right: 12px; }
  .del { display: inline-flex; align-items: center; gap: 4px; min-height: 36px; padding: 4px 16px; border-radius: 999px; color: var(--error); transition: background-color var(--fast); }
  .del:hover { background: var(--error-container); color: var(--on-error-container); }
  .del.sure { background: var(--error); color: #fff; }
  .foot { text-align: center; margin-top: 24px; }

  /* settings */
  .setstate { display: inline-flex; align-items: center; gap: 8px; margin-top: 12px; padding: 6px 14px; border-radius: 999px; background: var(--container); color: var(--ink-2); }
  .setstate.ok { background: var(--success-container); color: var(--on-success-container); }
  .setstate.wait { background: #fdecd2; color: #6b3203; }
  .settings { max-width: 860px; }
  .settings section { margin-top: 24px; padding: 8px 24px; background: var(--sheet); border: 1px solid var(--line); border-radius: 16px; }
  .settings h2 { font: 600 22px/28px var(--serif); padding: 14px 0 8px; }
  .set { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 16px 0; border-top: 1px solid var(--line); }
  .set > :first-child { flex: 1; min-width: 0; } .set > :last-child { flex: none; }
  .set h3 { font: 700 15px/20px var(--sans); } .set p { margin-top: 2px; color: var(--ink-2); max-width: 46ch; }
  .set .seg > * { padding: 4px 14px; letter-spacing: .2px; text-transform: none; white-space: nowrap; }
  .alerts { display: flex; flex-direction: column; align-items: flex-end; gap: 10px; } .alerts .seg button:disabled { cursor: default; }
  .bulk { position: fixed; left: 50%; bottom: max(16px, env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 4; display: flex; align-items: center; justify-content: center; gap: 8px; max-width: calc(100vw - 16px); padding: 10px 14px; background: var(--sheet); border: 1px solid var(--line); border-radius: 28px; box-shadow: 0 8px 28px rgba(19, 30, 25, .22); }
  .bulk .count { font-weight: 700; padding: 0 6px; white-space: nowrap; } .bulk button { white-space: nowrap; } .bulk button:disabled { opacity: .45; }
  body.selecting .toast { bottom: 96px; } body.selecting #viewGallery { padding-bottom: 96px; }
  .tick { display: none; position: absolute; top: 10px; right: 10px; width: 28px; height: 28px; border-radius: 50%; border: 2px solid #fff; background: rgba(23, 43, 36, .45); color: #fff; align-items: center; justify-content: center; }
  .tick svg { visibility: hidden; }
  .selecting .grid .tick { display: flex; } .selecting .grid .card { cursor: pointer; user-select: none; -webkit-user-select: none; } .selecting .grid .acts { display: none; }
  .grid .card.on { border-color: var(--primary); box-shadow: 0 0 0 2px var(--primary); } .grid .card.on .tick { background: var(--primary); } .grid .card.on .tick svg { visibility: visible; }
  #grid { overflow-anchor: none; } /* checkNew keeps the place itself */
  .set input { width: 200px; min-height: 44px; padding: 8px 12px; border: 1px solid var(--outline); border-radius: 10px; background: var(--low); color: var(--ink); font: 400 16px/20px var(--sans); }

  dialog { width: min(960px, calc(100vw - 24px)); max-width: none; padding: 16px; border: 1px solid var(--primary-container); border-radius: 16px; background: var(--stage); color: var(--on-stage); }
  dialog[open] { animation: enter 240ms cubic-bezier(.2,0,0,1); }
  dialog::backdrop { background: rgba(10,20,16,.75); }
  @keyframes enter { from { opacity: 0; transform: translateY(12px); } }
  .vmedia { aspect-ratio: 16 / 9; max-height: 75vh; width: 100%; border-radius: 12px; overflow: hidden; background: #000; }
  .vmedia video, .vmedia img { width: 100%; height: 100%; object-fit: contain; display: block; }
  .vbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; padding-top: 14px; }
  dialog .mono { color: var(--stage-muted); }
  dialog.sheetd { width: min(460px, calc(100vw - 24px)); padding: 24px; background: var(--sheet); color: var(--ink); border-color: var(--line); }
  .sheetd p { margin: 8px 0 16px; color: var(--ink-2); } .sheetd .row { flex-wrap: wrap; }
  .sheetd :focus-visible { outline-color: var(--primary); }
  .sheetd input { width: 100%; margin-bottom: 16px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--low); color: var(--ink); font: 500 12px/16px var(--mono); }
  .btn.go { background: var(--primary); color: #fff; border-color: var(--primary); } .btn.go:hover:not(:disabled) { background: var(--primary-container); }
  .btn.stop { color: var(--error); }
  .toast { position: fixed; left: 50%; bottom: max(24px, env(safe-area-inset-bottom)); transform: translateX(-50%); max-width: calc(100vw - 32px); padding: 10px 18px; border-radius: 999px; background: #28332e; color: #e7f4ec; opacity: 0; visibility: hidden; transition: opacity 160ms, visibility 160ms; z-index: 5; }
  .toast.show { opacity: 1; visibility: visible; }

  @media (max-width: 1023px) {
    .hero { grid-template-columns: minmax(0, 1fr); }
    .strip { grid-auto-columns: 224px; }
    .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
  @media (max-width: 767px) {
    .desk { display: none !important; } .phone { display: revert !important; } .row.phone, .btn.phone { display: flex !important; }
    .wrap { padding-left: 16px; padding-right: 16px; }
    .bar { padding-top: 8px; padding-bottom: 8px; gap: 8px; }
    .brand { gap: 8px; } .brand strong { font-size: 18px; line-height: 24px; }
    .emblem { width: 36px; height: 36px; }
    .overlay { padding: 10px; gap: 2px; } .overlay .mascot { width: 96px; margin: 0; }
    .bulk { width: calc(100vw - 16px); flex-wrap: wrap; border-radius: 20px; } .bulk .count { flex-basis: 100%; text-align: center; } .bulk button { flex: 1; justify-content: center; padding-left: 8px; padding-right: 8px; }
    body.selecting .toast { bottom: 128px; } body.selecting #viewGallery { padding-bottom: 128px; }
    nav.seg { gap: 0; } nav.seg > * { min-height: 36px; padding: 4px 9px; font-size: 11px; letter-spacing: .3px; }
    .settings section { padding: 4px 16px; } .set { flex-direction: column; align-items: stretch; gap: 12px; }
    .set .seg { display: flex; flex-wrap: wrap; border-radius: 22px; } .alerts { align-items: stretch; } .set .seg > * { flex: 1; justify-content: center; padding: 4px 4px; } .set input { flex: 1; width: auto; min-width: 0; }
    .pill { padding: 4px 10px; min-height: 28px; }
    main.wrap { padding-top: 16px; }
    .display { font-size: 28px; line-height: 34px; letter-spacing: -.25px; }
    .h-lg { font-size: 22px; line-height: 28px; }
    .controls { justify-content: center; } .controls .hint { text-align: center; }
    .controls .watch { flex: 1 0 auto; } .noises { gap: 12px; } .noises .row, .noises .seg { flex: 1 1 100%; } .noises .row { display: grid; grid-template-columns: repeat(3, 1fr); } .noises .seg > * { flex: 1; } .noises .row > *, .noises .seg > * { justify-content: center; padding-left: 8px; padding-right: 8px; }
    .controls .snap { width: 44px; height: 44px; padding: 0; } .controls .snap span { display: none; }
    section.recent { margin-top: 24px; } .strip { margin-top: 8px; } .batt { padding: 16px; }
    .today { margin-top: 24px; padding: 16px; background: var(--sheet); border: 1px solid var(--line); border-radius: 16px; }
    .scroll { flex-wrap: nowrap; overflow-x: auto; margin: 16px -16px 0; padding: 2px 16px 6px; scrollbar-width: none; }
    .grid { grid-template-columns: minmax(0, 1fr); gap: 16px; margin-top: 16px; }
  }
  @media (max-width: 379px) { .controls .watch { flex-basis: 100%; } }
  @media (max-width: 350px) { .emblem { display: none; } .bar { gap: 4px; } nav.seg > * { padding: 4px 7px; } }
  @media (prefers-reduced-motion: reduce) { *, *::before { animation: none !important; transition: none !important; } }
</style>
</head>
<body>
<svg width="0" height="0" style="position:absolute" aria-hidden="true">
  <symbol id="i-bird" viewBox="0 0 24 24"><path d="M16 7h.01M3.4 18H12a8 8 0 0 0 8-8V7a4 4 0 0 0-7.28-2.3L2 20M20 7l2 .5-2 .5M10 18v3M14 17.75V21M7 18a6 6 0 0 0 3.84-10.61"/></symbol>
  <symbol id="i-share" viewBox="0 0 24 24"><circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="M8.6 13.5l6.8 4M15.4 6.5l-6.8 4"/></symbol>
  <symbol id="i-batt" viewBox="0 0 24 24"><rect x="2" y="7" width="17" height="10" rx="2"/><path d="M22 11v2M6 10.500v3M9.500 10.500v3M13 10.500v3"/></symbol>
  <symbol id="i-charge" viewBox="0 0 24 24"><path d="M7 7H4a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2M14 7h3a2 2 0 0 1 2 2v6a2 2 0 0 1-2 2h-4M22 11v2M11 6l-3 6h5l-3 6"/></symbol>
  <symbol id="i-wifi" viewBox="0 0 24 24"><path d="M12 20h.01M2 8.800a15 15 0 0 1 20 0M5 12.900a10 10 0 0 1 14 0M8.500 16.400a5 5 0 0 1 7 0"/></symbol>
  <symbol id="i-clock" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></symbol>
  <symbol id="i-play" viewBox="0 0 24 24"><path fill="currentColor" d="M7 4.500l12 7.500-12 7.500z"/></symbol>
  <symbol id="i-stop" viewBox="0 0 24 24"><rect fill="currentColor" x="6" y="6" width="12" height="12" rx="1.500"/></symbol>
  <symbol id="i-sound" viewBox="0 0 24 24"><path d="M4 9v6h4l5 4V5L8 9zM16.500 9a4.500 4.500 0 0 1 0 6M19 6a9 9 0 0 1 0 12"/></symbol>
  <symbol id="i-mute" viewBox="0 0 24 24"><path d="M4 9v6h4l5 4V5L8 9zM17 9.500l5 5M22 9.500l-5 5"/></symbol>
  <symbol id="i-horn" viewBox="0 0 24 24"><path d="M3 10v4l11 4V6zM14 9.500a3 3 0 0 1 0 5M6 15v3a2 2 0 0 0 4 0v-1.500M19 8.500l2.500-1.500M19.500 12H22M19 15.500l2.500 1.500"/></symbol>
  <symbol id="i-photo" viewBox="0 0 24 24"><path d="M14.500 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3z"/><circle cx="12" cy="13" r="3.500"/></symbol>
  <symbol id="i-clip" viewBox="0 0 24 24"><rect x="2" y="6" width="14" height="12" rx="2"/><path d="M16 10.500l6-3.500v10l-6-3.500"/></symbol>
  <symbol id="i-spark" viewBox="0 0 24 24"><path d="M12 3l2 7 7 2-7 2-2 7-2-7-7-2 7-2z"/></symbol>
  <symbol id="i-next" viewBox="0 0 24 24"><path d="M5 12h14M13 6l6 6-6 6"/></symbol>
  <symbol id="i-keep" viewBox="0 0 24 24"><path d="M19 21l-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"/></symbol>
  <symbol id="i-filter" viewBox="0 0 24 24"><path d="M3 5h18l-7 8v6l-4 2v-8z"/></symbol>
  <symbol id="i-check" viewBox="0 0 24 24"><path d="M5 12.500l4.500 4.500L19 7.500"/></symbol>
  <symbol id="i-trash" viewBox="0 0 24 24"><path d="M3 6h18M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2M19 6l-1 14a2 2 0 0 1-2 1H8a2 2 0 0 1-2-1L5 6M10 11v6M14 11v6"/></symbol>
</svg>

<header class="top">
  <div class="wrap bar">
    <div class="brand">
      <img class="emblem" src="/face.webp" width="40" height="40" alt="" />
      <div><strong>PerchCam</strong><span class="mono" id="deviceName"></span></div>
    </div>
    <nav class="seg" aria-label="Views">
      <a href="#live" id="navLive">Live</a>
      <a href="#gallery" id="navGallery">Gallery</a>
      <a href="#settings" id="navSettings">Settings</a>
    </nav>
    <div class="util desk"><div class="util">
      <span class="mono" id="clock"></span>
      <button class="btn" id="shareBtn"><svg class="icon" aria-hidden="true"><use href="#i-share"/></svg>Share</button>
    </div></div>
  </div>
  <div class="telemetry"><div class="wrap">
    <span class="pill mono"><span class="dot" id="connDot"></span><span id="connText">checking…</span></span>
    <span class="pill mono" id="battPill" hidden><svg class="icon s" aria-hidden="true"><use id="battIcon" href="#i-batt"/></svg><span id="battText"></span></span>
    <span class="pill mono" id="wifiPill" hidden><svg class="icon s" aria-hidden="true"><use href="#i-wifi"/></svg><span id="wifiText"></span></span>
    <span class="pill mono quiet" id="seenPill" hidden><svg class="icon s" aria-hidden="true"><use href="#i-clock"/></svg><span id="seenText"></span></span>
  </div></div>
</header>

<main class="wrap" id="viewLive">
  <div class="hero">
    <section class="stage" aria-label="Live camera">
      <div class="row between"><h1 class="display">Feeder Live</h1><span class="mono" id="frameInfo"></span></div>
      <div class="finder">
        <img id="frame" alt="Picture from the feeder camera" hidden />
        <canvas id="video" role="img" aria-label="Live video from the feeder camera" hidden></canvas>
        <span class="livetag label" id="liveTag" hidden><i></i>Live</span>
        <span class="stale mono" id="staleTag" hidden></span>
        <div class="overlay" id="overlay"><img class="mascot" src="/mascot.webp" width="440" height="440" alt="" /><strong id="ovTitle">Camera is asleep</strong><span id="ovBody">Press Watch to wake it.</span></div>
      </div>
      <div class="row controls">
        <button class="btn watch" id="watchBtn"><svg class="icon" aria-hidden="true"><use id="watchIcon" href="#i-play"/></svg><span id="watchLabel">Watch</span></button>
        <span class="hint" id="watchHint">Watching keeps the camera awake</span>
        <button class="btn snap" id="hdBtn" aria-pressed="false" aria-label="High definition" title="Sharper picture, uses more battery" hidden>HD</button>
        <button class="btn snap" id="soundBtn" aria-pressed="false" aria-label="Sound" hidden><svg class="icon" aria-hidden="true"><use id="soundIcon" href="#i-mute"/></svg><span id="soundLabel">Sound off</span></button>
        <button class="btn snap" id="snapBtn" aria-label="Snap photo" title="Start watching first" disabled><svg class="icon" aria-hidden="true"><use href="#i-photo"/></svg><span>Snap photo</span></button>
        <button class="btn snap" id="noiseBtn" aria-label="Play a sound" aria-expanded="false" aria-controls="noises" title="Start watching first" disabled><svg class="icon" aria-hidden="true"><use href="#i-horn"/></svg><span>Play sound</span></button>
      </div>
      <div class="noises" id="noises" role="group" aria-label="Play a sound at the feeder" hidden>
        <div class="row" id="noiseList"></div>
        <div class="seg" id="noiseVol" role="group" aria-label="Volume"></div>
        <span class="hint">Plays at the feeder. It may scare birds away, and clips will record it. Owls get used to calls: play a few, and stop if one answers.</span>
      </div>
    </section>

    <aside class="journal desk" aria-label="Today">
      <div style="display:flex;flex-direction:column;height:100%">
        <div class="tab label"><svg class="icon s" aria-hidden="true"><use href="#i-spark"/></svg>Field journal · Today</div>
        <div class="sheet">
          <div class="row between"><h2>Today’s highlights</h2><span class="mono" id="todayDate"></span></div>
          <div class="stats">
            <div><b id="nVisits">–</b><span class="label">Visits</span></div>
            <div><b id="nSpecies">–</b><span class="label">Species</span></div>
            <div><b id="nKept" style="color:var(--secondary)">–</b><span class="label">Kept</span></div>
          </div>
          <div id="sights"></div>
          <footer class="row between"><span id="galleryNote"></span>
            <a class="more label" href="#gallery">Open gallery<svg class="icon s" aria-hidden="true"><use href="#i-next"/></svg></a></footer>
        </div>
      </div>
    </aside>
  </div>

  <section class="recent" aria-label="Recent visits">
    <div class="row between wraps">
      <h2 class="h-lg">Recent visits</h2>
      <div class="desk"><div class="row" id="stripFilter" role="group" aria-label="Filter recent visits"></div></div>
      <a class="phone more label" href="#gallery">See all</a>
    </div>
    <div class="strip" id="strip"><span class="empty">Loading…</span></div>
  </section>

  <section class="recent" aria-labelledby="hBatt">
    <div class="row between wraps"><h2 class="h-lg" id="hBatt">Battery</h2><div class="seg" id="battRange" role="group" aria-label="Time shown"></div></div>
    <div class="batt">
      <div class="row between wraps"><div><div class="now" id="battNow">–</div><p id="battNote"></p></div><span class="battkey" id="battKey" hidden><i></i>Charging</span></div>
      <div class="plot" id="plot" role="group" tabindex="0" aria-label="Battery voltage over time. Use the left and right arrow keys to read it."></div>
      <details id="battTable"><summary>Show the numbers</summary><div class="rows" tabindex="0" role="group" aria-label="Battery readings"></div></details>
    </div>
  </section>

  <section class="today row between phone">
    <div><div class="label" style="color:var(--secondary);margin-bottom:4px">Today’s journal</div><div class="name" id="todayLine"></div></div>
    <a class="chip label" href="#gallery" style="text-decoration:none;color:var(--primary)">Gallery</a>
  </section>
</main>

<main class="wrap" id="viewGallery" hidden>
  <div class="row between wraps" style="align-items:flex-end;gap:16px">
    <div>
      <h1 class="display">Photos &amp; Clips</h1>
      <p id="retention" style="color:var(--ink-2);margin-top:4px"></p>
    </div>
    <div class="row"><button class="chip label" id="selectBtn" aria-pressed="false">Select</button><div class="desk"><div class="seg" id="mediaTabs" role="group" aria-label="Photos or clips"></div></div></div>
  </div>
  <div class="desk"><div class="filters row between wraps">
    <div class="row wraps" id="speciesChips" role="group" aria-label="Species"></div>
    <div class="row">
      <button class="chip label" id="keptBtn" aria-pressed="false"><svg class="icon s" aria-hidden="true"><use href="#i-keep"/></svg>Kept only</button>
      <button class="chip label" id="birdsBtn" aria-pressed="false"><svg class="icon s" aria-hidden="true"><use href="#i-filter"/></svg>Hide no-bird</button>
    </div>
  </div></div>
  <div class="phone row scroll" id="phoneChips" role="group" aria-label="Filter"></div>
  <div class="grid" id="grid"></div>
  <div class="foot"><p class="empty" id="gridNote" role="status"></p><button class="btn" id="moreBtn" hidden>Load more</button></div>
  <div class="bulk" id="bulk" role="toolbar" aria-label="Selected visits" hidden>
    <span class="count" id="bulkCount" role="status"></span>
    <button class="chip label" id="bulkAll"></button>
    <button class="chip label" id="bulkKeep"><svg class="icon s" aria-hidden="true"><use href="#i-keep"/></svg><span></span></button>
    <button class="del label" id="bulkDel"><svg class="icon s" aria-hidden="true"><use href="#i-trash"/></svg><span></span></button>
    <button class="chip label" id="bulkDone">Done</button>
  </div>
</main>

<main class="wrap" id="viewSettings" hidden>
  <h1 class="display">Settings</h1>
  <p class="setstate" id="setState" role="status">Loading…</p>
  <div class="settings" id="setBox" hidden>
    <section aria-labelledby="h1s"><h2 id="h1s">Visits</h2>
      <div class="set"><div><h3 id="lMotion">Motion photos</h3><p>The camera’s on/off switch. When off, nothing at the feeder is photographed and there are no alerts. Live view still works. Motion still wakes the camera for a moment, which uses a little battery.</p></div><div class="seg" data-set="motion" role="group" aria-labelledby="lMotion"></div></div>
      <!-- Hidden: it made no difference when measured (agent/settings.go, pirLevels). -->
      <div class="set" hidden><div><h3 id="lSens">Motion sensitivity</h3><p>Lower it if wind or shadows set the camera off. Raise it if it misses small birds.</p></div><div class="seg" data-set="sensitivity" role="group" aria-labelledby="lSens"></div></div>
      <div class="set"><div><h3 id="lGap">Time between visits</h3><p>The shortest wait before the next photo. Longer saves battery when one bird stays a while.</p></div><div class="seg" data-set="gapS" role="group" aria-labelledby="lGap"></div></div>
      <div class="set"><div><h3 id="lClip">Clip length</h3><p>Video saved with each photo. Shorter saves battery.</p></div><div class="seg" data-set="clipS" role="group" aria-labelledby="lClip"></div></div>
      <div class="set"><div><h3 id="lSound">Sound</h3><p>Use the microphone in clips and live view. Turn it off if people talk nearby.</p></div><div class="seg" data-set="sound" role="group" aria-labelledby="lSound"></div></div>
    </section>
    <section aria-labelledby="h3s"><h2 id="h3s">Alerts</h2>
      <div class="set"><div><h3 id="lAlert">Alerts on this device</h3><p id="alertText">A notification when something visits. At most one every 15 minutes, but a new species always gets through. Each phone or computer has its own choice.</p></div><div class="alerts"><div class="seg" id="alertLevel" role="group" aria-labelledby="lAlert"></div><button class="btn" id="alertTest" hidden>Send a test</button></div></div>
    </section>
    <section aria-labelledby="h2s"><h2 id="h2s">Naming birds</h2>
      <form class="set" id="regionForm"><div><label for="region"><h3>Region</h3></label><p>Rules out birds that don’t live near you. A state or province is enough. It is sent to Anthropic with each photo that needs a name.</p></div>
        <div class="row"><input id="region" maxlength="60" autocomplete="off" placeholder="State or province" /><button class="btn go" id="regionBtn">Save</button></div></form>
    </section>
  </div>
</main>

<dialog id="viewer" aria-labelledby="vTitle">
  <div class="vmedia" id="vMedia"></div>
  <div class="vbar">
    <div><div class="h-md" id="vTitle"></div><div class="mono" id="vWhen"></div></div>
    <div class="row"><button class="btn snap" id="vShare" hidden>Share</button><button class="btn snap" id="vSwap" hidden></button><button class="btn snap" id="vClose">Close</button></div>
  </div>
</dialog>
<dialog id="shareDlg" class="sheetd" aria-labelledby="sTitle">
  <div class="h-md" id="sTitle"></div>
  <p id="sText"></p>
  <input id="sUrl" readonly aria-label="Link" hidden />
  <div class="row">
    <button class="btn go" id="sMake">Create link</button>
    <button class="btn go" id="sSend" hidden>Send</button>
    <button class="btn" id="sCopy" hidden>Copy link</button>
    <button class="btn stop" id="sStop" hidden>Stop sharing</button>
    <button class="btn" id="sClose">Close</button>
  </div>
</dialog>
<div class="toast" id="toast" role="status"></div>

<script>
(function () {
  "use strict";
  var DEVICE = new URLSearchParams(location.search).get("device") || "feeder-01";
  var DEV = encodeURIComponent(DEVICE);
  var FRAME_MS = 1000;      // poll the live frame ~1/sec
  var STATUS_MS = 5000;     // refresh status every 5s
  var REWAKE_MS = 45000;    // extend the wake before its 120s window lapses
  var WAKE_TTL = 120;
  var FRESH_MS = 8000;      // an older frame is not live
  var WATCH_MAX_MS = 600000; // then ask, so that a forgotten tab does not empty the battery
  var DAY = 86400000;

  var $ = function (id) { return document.getElementById(id); };

  // ---- helpers ------------------------------------------------------------
  function api(path, opts) { return fetch(path, Object.assign({ credentials: "same-origin" }, opts || {})); }
  function getJson(path) {
    return api(path).then(function (r) { if (!r.ok) throw new Error("status " + r.status); return r.json(); });
  }
  function send(method, path, body) {
    return api(path, { method: method, headers: { "content-type": "application/json" }, body: body ? JSON.stringify(body) : undefined })
      .then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (d) {
          if (!r.ok) throw new Error(d.error || "status " + r.status);
          return d;
        });
      });
  }
  // el("div", "class", child or text, ...): text is never parsed as HTML
  function el(tag, cls) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    for (var i = 2; i < arguments.length; i++) if (arguments[i] != null) e.append(arguments[i]);
    return e;
  }
  function nobody(text) {
    var i = el("img"); i.src = "/mascot.webp"; i.alt = "";
    return el("div", "nobody", i, el("p", "empty", text));
  }
  function icon(name) {
    var NS = "http://www.w3.org/2000/svg";
    var s = document.createElementNS(NS, "svg"), u = document.createElementNS(NS, "use");
    s.setAttribute("class", "icon s"); s.setAttribute("aria-hidden", "true");
    u.setAttribute("href", "#i-" + name); s.append(u);
    return s;
  }
  function fmtAgo(ms) {
    var s = Math.max(Math.round(ms / 1000), 0);
    if (s < 60) return s + "s ago";
    if (s < 3600) return Math.round(s / 60) + "m ago";
    if (s < 172800) return Math.round(s / 3600) + "h ago";
    return Math.round(s / 86400) + "d ago";
  }
  function plural(n, one) { return n + " " + one + (n === 1 ? "" : "s"); }
  var toastTimer;
  function toast(text) {
    $("toast").textContent = text; $("toast").classList.add("show");
    clearTimeout(toastTimer); toastTimer = setTimeout(function () { $("toast").classList.remove("show"); }, 3500);
  }

  // ---- visits -------------------------------------------------------------
  function isBird(v) { return v.id.status !== "no_bird"; }
  function title(v) {
    var s = v.id.status, top = v.id.species[0], name = top && (top.commonName || top.speciesId);
    if (s === "no_bird") return "No bird";
    if (name) return s === "identified" ? name : "Possibly " + name;
    return s === "pending" || s === "queued" ? "Not identified yet" : "Unidentified";
  }
  function day(v) { return new Date(v.startedAt).toLocaleDateString([], { month: "short", day: "numeric" }); }
  function time(v) { return new Date(v.startedAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); }
  function length(v) {
    var s = Math.max(Math.round((v.durationMs || 0) / 1000), 1);
    return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
  }
  function thumb(v) {
    var i = el("img"); i.loading = "lazy"; i.alt = "";
    i.onerror = function () { i.remove(); };
    var src = v.media.thumbUrl || v.media.stillUrl;
    if (src) i.src = src;
    return i;
  }

  // ---- status -------------------------------------------------------------
  function setConn(on, text) { $("connDot").className = "dot" + (on ? " on" : ""); $("connText").textContent = text; }
  // Seen: over its link, or by a check-in. After a short wake there is only the check-in.
  var seenAt = 0;
  function saw(ms) {
    if (ms > seenAt) seenAt = ms;
    if (seenAt) { $("seenPill").hidden = false; $("seenText").textContent = "seen " + fmtAgo(Date.now() - seenAt); }
  }
  function loadStatus() {
    getJson("/v1/devices/" + DEV + "/link").then(function (s) {
      setConn(s.connected, s.connected ? "awake · linked" : "asleep");
      saw(s.lastSeenMs || 0);
    }).catch(function () { setConn(false, "status unavailable"); });

    getJson("/v1/devices").then(function (d) {
      var dev = d.devices.filter(function (x) { return x.device_id === DEVICE; })[0];
      if (!dev) return;
      saw(Date.parse(dev.last_seen) || 0);
      if (dev.battery_mv != null) {
        $("battPill").hidden = false;
        $("battText").textContent = (dev.battery_mv / 1000).toFixed(2) + " V";
        $("battPill").title = dev.charging ? "Charging" : "On battery";
        $("battIcon").setAttribute("href", dev.charging ? "#i-charge" : "#i-batt");
      }
      showWifi(dev.rssi);
    }).catch(function () {});
  }
  // Signal at the camera's last check-in, in dBm: nearer to 0 is stronger.
  function showWifi(rssi) {
    $("wifiPill").hidden = !(rssi < 0);
    if (!(rssi < 0)) return;
    var n = rssi >= -55 ? 4 : rssi >= -67 ? 3 : rssi >= -75 ? 2 : 1;
    $("wifiText").textContent = "Wi-Fi " + ["", "weak", "fair", "good", "excellent"][n];
    $("wifiPill").classList.toggle("warn", n <= 2);
    $("wifiPill").title = rssi + " dBm at the last check-in";
  }

  // ---- live frames --------------------------------------------------------
  var watching = false, live = false, frameUrl = null, frameTimer = null, rewakeTimer = null, limitTimer = null;
  function setLive(on) {
    var changed = live !== on;
    live = on;
    $("liveTag").hidden = !on;
    $("snapBtn").disabled = !on || snapping;
    $("snapBtn").title = $("noiseBtn").title = on ? "" : "Start watching first";
    $("noiseBtn").disabled = !on;
    if (changed) drawNoises(); // not at every picture: a click could fall in between
  }
  function showOverlay(head, body) {
    $("overlay").hidden = false; $("ovTitle").textContent = head; $("ovBody").textContent = body;
    $("staleTag").hidden = true; setLive(false);
  }
  function pollFrame() {
    if (player.fresh()) return;
    api("/v1/live/frame?device=" + DEV).then(function (r) {
      if (r.status !== 200) return;
      if (player.fresh()) return;
      var age = Number(r.headers.get("x-frame-age-ms"));
      if (age >= FRESH_MS && watching) { // from before this wake, or the camera went quiet
        if (live) showOverlay("Waiting for the camera…", "No new picture for a few seconds.");
        return;
      }
      return r.blob().then(function (b) {
        var url = URL.createObjectURL(b), img = $("frame");
        img.onload = function () { $("frameInfo").textContent = img.naturalWidth + "×" + img.naturalHeight; };
        img.hidden = false; $("video").hidden = true; img.src = url;
        if (frameUrl) URL.revokeObjectURL(frameUrl);
        frameUrl = url;
        $("overlay").hidden = true;
        setLive(watching);
        $("staleTag").hidden = watching;
        var at = new Date(Date.now() - age), today = at.toDateString() === new Date().toDateString();
        $("staleTag").textContent = "last picture · " + (today ? "" : at.toLocaleDateString([], { month: "short", day: "numeric" }) + ", ") +
          at.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
      });
    }).catch(function () {});
  }

  // ---- live video: H.264 and sound over a WebSocket (INTERFACES 6a) --------
  // Pictures are polled as well until the first video frame, and whenever the video stops.
  var player = (function () {
    var KEEP_MIN = 350, KEEP_MAX = 2000;  // how long to hold frames, ms: evens out an uneven connection
    var can = "VideoDecoder" in window && "WebSocket" in window;
    var ws = null, on = false, retry = null, raf = 0, got = 0, tries = 0;
    var decoder = null, codec = "", needKey = true, waiting = [], ready = [];
    var drawnAt = -1e9, times = [], size = "";
    // The camera's clock against ours: base is the least (arrival - camera time) of late.
    var base = null, low = Infinity, lowBefore = Infinity, lowSince = 0, keep = KEEP_MIN, lateAt = 0, began = 0;
    var ctx = null, soundOn = false, soundNext = 0, hd = false;
    var ulaw = new Float32Array(256);
    for (var i = 0; i < 256; i++) {
      var u = ~i & 255, m = (((u & 15) << 3) + 132 << (u >> 4 & 7)) - 132;
      ulaw[i] = (u & 128 ? -m : m) / 32768;
    }

    function clock(t, now) {
      var d = now - t;
      if (now - lowSince > 5000) { lowBefore = low; low = Infinity; lowSince = now; }
      low = Math.min(low, d);
      var want = Math.min(low, lowBefore);
      base = base === null || want < base || want - base > 1000 ? want : base + Math.min(want - base, 1);
    }
    function late(now) {
      if (now - began < 1500 || now - lateAt < 300) return; // the start is always late
      lateAt = now; keep = Math.min(keep * 1.25 + 50, KEEP_MAX);
    }
    function reset() {
      if (decoder && decoder.state !== "closed") decoder.close();
      ready.forEach(function (f) { f.close(); });
      decoder = null; codec = ""; needKey = true; waiting = []; ready = [];
    }
    // The old one may still finish its last frames, so that a change of size leaves no gap.
    function newDecoder(c) {
      var old = decoder;
      if (old && old.state === "configured") {
        old.flush().catch(function () {}).then(function () { if (old.state !== "closed") old.close(); });
      }
      codec = c;
      var d = decoder = new VideoDecoder({
        output: function (v) {
          if (!on) { v.close(); return; }
          ready.push(v);
          ready.sort(function (a, b) { return a.timestamp - b.timestamp; });
        },
        error: function (e) { console.warn("video", e.message); if (decoder === d) { decoder = null; needKey = true; } }
      });
      d.configure({ codec: c, optimizeForLatency: true });
    }
    // "avc1.PPCCLL" from the parameter set at the start of a key frame.
    function codecOf(b) {
      for (var i = 0; i + 6 < Math.min(b.length, 200); i++) {
        if (b[i] === 0 && b[i + 1] === 0 && b[i + 2] === 1 && (b[i + 3] & 31) === 7) {
          return "avc1." + [b[i + 4], b[i + 5], b[i + 6]].map(function (x) { return x.toString(16).padStart(2, "0"); }).join("");
        }
      }
      return "";
    }
    function decode(f) {
      if (f.key) {
        var c = codecOf(f.data);
        if (!decoder || c !== codec) {
          if (!c) return;
          newDecoder(c);
        }
        needKey = false;
      }
      if (needKey || !decoder) return;
      decoder.decode(new EncodedVideoChunk({ type: f.key ? "key" : "delta", timestamp: f.t * 1000, data: f.data }));
    }
    function play(t, b, now) {
      if (!soundOn || !ctx || ctx.state !== "running") return;
      var due = ctx.currentTime + (t + base + keep - now) / 1000;
      if (due < ctx.currentTime) { late(now); return; }
      if (due < soundNext - 0.12) return;            // ahead of the picture: leave this out
      if (due > soundNext + 0.12) soundNext = due;   // behind, or the first
      var a = ctx.createBuffer(1, b.length, 16000), x = a.getChannelData(0);
      for (var i = 0; i < b.length; i++) x[i] = ulaw[b[i]];
      var s = ctx.createBufferSource();
      s.buffer = a; s.connect(ctx.destination); s.start(soundNext);
      soundNext += b.length / 16000;
    }
    function receive(e) {
      if (typeof e.data === "string") return;
      if (++got === 20) { ws.send("20" + (hd ? "h" : "")); got = 0; }
      tries = 0;
      var v = new DataView(e.data), now = performance.now(), t = v.getUint32(2), b = new Uint8Array(e.data, 6);
      clock(t, now);
      if (v.getUint8(0) === 1) {
        if (t + base + keep < now) late(now);
        waiting.push({ t: t, key: v.getUint8(1) === 1, data: b });
      } else if (v.getUint8(0) === 2) play(t, b, now);
    }
    function tick() {
      raf = requestAnimationFrame(tick);
      if (base === null) return;
      var now = performance.now(), at = now - base - keep; // camera time to show now
      // Decode shortly before showing: decoders hold only a few finished frames.
      try {
        while (waiting.length && waiting[0].t <= at + 150) decode(waiting.shift());
      } catch (e) { console.warn("video", e.message); reset(); }
      if (now - lateAt > 10000 && now - began > 10000) { lateAt = now; keep = Math.max(keep - 50, KEEP_MIN); }
      var show = null;
      while (ready.length && (ready[0].timestamp / 1000 <= at || now - drawnAt > 1000)) {
        if (show) show.close();
        show = ready.shift();
      }
      if (show) draw(show, now);
      else if (live && !$("video").hidden && now - drawnAt > 4000) showOverlay("Waiting for the camera…", "No new picture for a few seconds.");
    }
    function draw(f, now) {
      var c = $("video");
      if (c.width !== f.displayWidth || c.height !== f.displayHeight) { c.width = f.displayWidth; c.height = f.displayHeight; }
      c.getContext("2d").drawImage(f, 0, 0);
      f.close();
      drawnAt = now;
      times.push(now);
      while (now - times[0] > 3000) times.shift();
      size = c.width + "×" + c.height;
      if (c.hidden || !live) {
        c.hidden = false; $("frame").hidden = true; $("overlay").hidden = true; $("staleTag").hidden = true;
        $("soundBtn").hidden = false; $("hdBtn").hidden = false; setLive(true);
      }
      if (times.length > 1) $("frameInfo").textContent = size + " · " + Math.round((times.length - 1) * 1000 / (now - times[0])) + " fps";
    }
    function connect() {
      base = null; low = lowBefore = Infinity; lowSince = began = performance.now(); got = 0; soundNext = 0;
      ws = new WebSocket(location.origin.replace("http", "ws") + "/v1/live/watch?device=" + DEV + (hd ? "&hd=1" : ""));
      ws.binaryType = "arraybuffer";
      ws.onmessage = receive;
      ws.onclose = function () {
        if (!on || ws !== this) return;
        reset();
        retry = setTimeout(connect, ++tries > 3 ? 10000 : 2000);
      };
    }
    function sound(want) {
      soundOn = want; soundNext = 0;
      $("soundBtn").setAttribute("aria-pressed", String(want));
      $("soundLabel").textContent = want ? "Sound on" : "Sound off";
      $("soundIcon").setAttribute("href", want ? "#i-sound" : "#i-mute");
      try { localStorage.setItem("liveSound", want ? "1" : ""); } catch (e) { /* private window */ }
      if (want && !ctx) ctx = new (window.AudioContext || window.webkitAudioContext)({ sampleRate: 16000 });
      if (ctx) { if (want) ctx.resume(); else ctx.suspend(); }
    }
    $("soundBtn").addEventListener("click", function () { sound(!soundOn); });
    function setHd(want) {
      hd = want;
      $("hdBtn").setAttribute("aria-pressed", String(want));
      if (ws && ws.readyState === 1) ws.send("0" + (want ? "h" : ""));
    }
    $("hdBtn").addEventListener("click", function () { setHd(!hd); });

    return {
      // Call these from a click: browsers allow sound only then.
      start: function () {
        if (!can) return;
        on = true; tries = 0; drawnAt = -1e9; times = []; keep = KEEP_MIN;
        var again = false;
        try { again = !!localStorage.getItem("liveSound"); } catch (e) { /* private window */ }
        if (again) sound(true);
        connect(); raf = requestAnimationFrame(tick);
      },
      stop: function () {
        if (!on) return;
        on = false; clearTimeout(retry); cancelAnimationFrame(raf);
        var w = ws; ws = null; if (w) w.close();
        if (ctx) ctx.suspend();
        reset(); drawnAt = -1e9; setHd(false); $("hdBtn").hidden = true; $("soundBtn").hidden = true; $("frameInfo").textContent = "";
      },
      fresh: function () { return performance.now() - drawnAt < 3000; }
    };
  })();

  function sendWake() {
    return send("POST", "/v1/devices/" + DEV + "/wake", { reason: "watch", ttlS: WAKE_TTL });
  }
  function setWatching(on) {
    watching = on;
    $("watchLabel").textContent = on ? "Stop" : "Watch";
    $("watchIcon").setAttribute("href", on ? "#i-stop" : "#i-play");
    $("watchHint").textContent = on ? "Watching · the camera stays awake" : "Watching keeps the camera awake";
    clearInterval(frameTimer); clearInterval(rewakeTimer); clearTimeout(limitTimer);
    player.stop(); openNoises(false);
    if (!on) return showOverlay("Paused", "Press Watch to wake the camera again.");
    showOverlay("Waking the camera…", "The first picture takes a few seconds.");
    player.start();
    limitTimer = setTimeout(function () {
      setWatching(false);
      showOverlay("Still watching?", "Paused after 10 minutes to save the camera’s battery. Press Watch to go on.");
    }, WATCH_MAX_MS);
    sendWake().catch(function () { if (watching) showOverlay("Could not reach the camera", "Still trying. Check your connection."); });
    pollFrame();
    frameTimer = setInterval(pollFrame, FRAME_MS);
    rewakeTimer = setInterval(function () { sendWake().catch(function () {}); }, REWAKE_MS);
  }
  $("watchBtn").addEventListener("click", function () { setWatching(!watching); });
  document.addEventListener("visibilitychange", function () {
    if (document.hidden && watching) setWatching(false); // don't hold the camera awake in a hidden tab
  });

  var snapping = false;
  // From the video if it runs, else the camera's last picture.
  function takeSnap() {
    var path = "/v1/devices/" + DEV + "/snap";
    if (!player.fresh()) return send("POST", path);
    return new Promise(function (done) { $("video").toBlob(done, "image/jpeg", 0.92); }).then(function (b) {
      return api(path, { method: "POST", headers: { "content-type": "image/jpeg" }, body: b });
    }).then(function (r) { if (!r.ok) throw new Error("status " + r.status); });
  }
  $("snapBtn").addEventListener("click", function () {
    snapping = true; $("snapBtn").disabled = true;
    takeSnap().then(function () {
      toast("Photo saved to the gallery"); refresh();
    }).catch(function (e) {
      toast(e.message === "no_live_frame" ? "No live picture to save right now" : "The photo could not be saved");
    }).then(function () { snapping = false; $("snapBtn").disabled = !live; });
  });

  // ---- sounds at the feeder ------------------------------------------------
  var noise = null, noiseVol = "quiet"; // noise: the one playing
  try { if (/^(medium|loud)$/.test(localStorage.getItem("noiseVol"))) noiseVol = localStorage.getItem("noiseVol"); } catch (e) { /* private window */ }
  function openNoises(on) { $("noises").hidden = !on; $("noiseBtn").setAttribute("aria-expanded", String(on)); drawNoises(); }
  function drawNoises() {
    var list = $("noiseList");
    if (!list.children.length) [["chirp", "Chirp"], ["chime", "Chime"], ["scare", "Scare off"], ["hawk", "Hawk"], ["whinny", "Owl whinny"], ["trill", "Owl trill"]].forEach(function (n) {
      var b = el("button", "btn snap", n[1]); b.dataset.k = n[0]; b.onclick = function () { playNoise(n[0]); }; list.append(b);
    });
    // Not "disabled" while one plays: that would take the keyboard focus away.
    for (var i = 0; i < list.children.length; i++) {
      var b = list.children[i];
      b.disabled = !live; b.setAttribute("aria-disabled", String(!!noise)); b.style.opacity = noise && noise !== b.dataset.k ? .5 : "";
    }
    chips($("noiseVol"), [["quiet", "Quiet"], ["medium", "Medium"], ["loud", "Loud"]], noiseVol, function (v) {
      noiseVol = v; drawNoises();
      try { localStorage.setItem("noiseVol", v); } catch (e) { /* private window */ }
    }, "");
  }
  function playNoise(k) {
    if (noise || !live) return;
    noise = k; drawNoises(); toast("Playing at the feeder…");
    send("POST", "/v1/devices/" + DEV + "/sound", { sound: k, volume: noiseVol }).then(function () { toast("Played at the feeder"); }, function (e) {
      toast({ asleep: "The camera is asleep, so nothing was played", busy: "Another sound is still playing",
        no_answer: "The camera did not answer. It may not have played." }[e.message] || "The sound could not be played");
    }).then(function () { noise = null; drawNoises(); });
  }
  $("noiseBtn").addEventListener("click", function () { openNoises($("noises").hidden); });

  // ---- live view: today and recent visits ----------------------------------
  var shareDays = 0; // 0: sharing is off
  var totals = { total: 0, clips: 0, photos: 0, species: [] };
  function loadSummary() {
    var midnight = new Date(); midnight.setHours(0, 0, 0, 0);
    return getJson("/v1/summary?device=" + DEV + "&since=" + encodeURIComponent(midnight.toISOString())).then(function (d) {
      $("nVisits").textContent = d.today.visits; $("nSpecies").textContent = d.today.species; $("nKept").textContent = d.today.kept;
      $("todayLine").textContent = plural(d.today.visits, "visit") + " · " + d.today.species + " species";
      $("todayDate").textContent = midnight.toLocaleDateString([], { month: "short", day: "numeric" }).toUpperCase();
      $("galleryNote").textContent = plural(d.gallery.total, "item") + " in the gallery";
      $("retention").textContent = "Deleted after " + d.retentionDays + " days unless marked Keep.";
      totals = d.gallery;
      if (shareDays !== d.shareDays) { shareDays = d.shareDays; items.forEach(function (v) { if (v.redraw) v.redraw(); }); }
      drawFilters();
    }).catch(function () {});
  }

  var recent = [], stripMode = "all";
  function loadRecent() {
    getJson("/v1/events?device=" + DEV + "&limit=12").then(function (d) { recent = d.items; drawRecent(); })
      .catch(function () { $("strip").replaceChildren(el("span", "empty", "Could not load visits.")); });
    getJson("/v1/events?device=" + DEV + "&birds=1&limit=30").then(function (d) {
      var today = new Date().toDateString(), seen = {};
      var best = d.items.filter(function (v) {
        var id = v.id.status === "identified" && v.id.species[0].speciesId;
        if (!id || seen[id] || new Date(v.startedAt).toDateString() !== today) return false;
        return (seen[id] = true);
      }).slice(0, 3);
      $("sights").replaceChildren.apply($("sights"), best.length ? best.map(function (v) {
        var b = el("button", "sight", thumb(v), el("span", "", el("span", "name", title(v)), el("br"),
          el("span", "mono", time(v) + " · " + (v.media.clipUrl ? length(v) + " clip" : "Photo"))));
        b.onclick = function () { openVisit(v); };
        return b;
      }) : [nobody("No birds identified yet today.")]);
    }).catch(function () {});
  }
  function drawRecent() {
    var birds = recent.filter(isBird).length;
    chips($("stripFilter"), [["all", "All (" + recent.length + ")"], ["birds", "Birds only (" + birds + ")"], ["empty", "No bird (" + (recent.length - birds) + ")"]],
      stripMode, function (m) { stripMode = m; drawRecent(); });
    var list = recent.filter(function (v) { return stripMode === "all" || isBird(v) === (stripMode === "birds"); });
    $("strip").replaceChildren.apply($("strip"), list.length ? list.map(function (v) {
      var tag = v.media.clipUrl ? el("span", "tag br mono", icon("play"), length(v)) : el("span", "tag br mono", icon("photo"), "Photo");
      tag.style.color = "var(--on-stage)";
      var c = el("button", "card", el("span", "pic", thumb(v), tag),
        el("span", "txt", el("span", "name" + (isBird(v) ? "" : " none"), title(v)), el("span", "mono", day(v) + ", " + time(v))));
      c.onclick = function () { openVisit(v); };
      return c;
    }) : [el("span", "empty", recent.length ? "Nothing here among the latest visits." : "No visits yet.")]);
  }

  // A row of buttons of which one is on. Redrawing keeps the keyboard focus.
  function chips(box, items, on, pick, cls) {
    var focused = box.contains(document.activeElement) && document.activeElement.dataset.k;
    box.replaceChildren.apply(box, items.map(function (it) {
      var b = el("button", cls == null ? "chip label" : cls, it[2] ? icon(it[2]) : null, it[1]);
      b.dataset.k = it[0]; b.setAttribute("aria-pressed", String(it[0] === on));
      b.onclick = function () { pick(it[0]); };
      return b;
    }));
    if (focused) for (var i = 0; i < box.children.length; i++) if (box.children[i].dataset.k === focused) box.children[i].focus();
  }

  // ---- gallery ------------------------------------------------------------
  var want = { media: "all", species: "all", kept: false, birds: false };
  var items = [], cursor = null, request = 0;
  function drawFilters() {
    chips($("mediaTabs"), [["all", "All (" + totals.total + ")"], ["clip", "Clips (" + totals.clips + ")", "clip"], ["photo", "Photos (" + totals.photos + ")", "photo"]],
      want.media, function (m) { want.media = m; filter(); }, "");
    var species = [["all", "All species"]].concat(totals.species.map(function (s) { return [s.speciesId, s.commonName || s.speciesId]; }));
    if (want.species !== "all" && !totals.species.some(function (s) { return s.speciesId === want.species; })) species.push([want.species, want.species]);
    chips($("speciesChips"), species, want.species, function (s) { want.species = s; filter(); });
    $("keptBtn").setAttribute("aria-pressed", String(want.kept));
    $("birdsBtn").setAttribute("aria-pressed", String(want.birds));
    // The phone has one row, one choice at a time.
    var one = want.kept ? "kept" : want.birds ? "birds" : want.media;
    chips($("phoneChips"), [["all", "All"], ["kept", "Kept"], ["clip", "Clips"], ["photo", "Photos"], ["birds", "Birds only"]], one, function (k) {
      want = { media: k === "clip" || k === "photo" ? k : "all", species: "all", kept: k === "kept", birds: k === "birds" };
      filter();
    });
  }
  $("keptBtn").onclick = function () { want.kept = !want.kept; filter(); };
  $("birdsBtn").onclick = function () { want.birds = !want.birds; filter(); };
  function filter() { drawFilters(); loadGallery(false); }

  function galleryQuery() {
    var q = "/v1/events?device=" + DEV + "&limit=24";
    if (want.media !== "all") q += "&media=" + want.media;
    if (want.species !== "all") q += "&species=" + encodeURIComponent(want.species);
    if (want.kept) q += "&kept=1";
    if (want.birds) q += "&birds=1";
    return q;
  }
  function loadGallery(more) {
    var mine = ++request; // a newer request makes this one's answer worthless
    var q = galleryQuery();
    if (more && cursor) q += "&cursor=" + encodeURIComponent(cursor);
    $("moreBtn").disabled = true;
    return getJson(q).then(function (d) {
      if (mine !== request) return;
      if (!more) { items = []; $("grid").replaceChildren(); clearPicks(); }
      cursor = d.nextCursor;
      d.items.forEach(function (v) { items.push(v); $("grid").append(galleryCard(v)); });
      gridNote();
    }).catch(function () {
      if (mine !== request) return;
      if (!more) { items = []; cursor = null; $("grid").replaceChildren(); }
      $("gridNote").textContent = "Could not load the gallery.";
      $("moreBtn").hidden = !cursor; $("moreBtn").disabled = false;
    });
  }
  function gridNote() {
    $("gridNote").textContent = items.length ? (cursor ? "" : plural(items.length, "item")) :
      totals.total ? "Nothing matches these filters." : "No photos or clips yet.";
    $("moreBtn").hidden = !cursor; $("moreBtn").disabled = false;
    drawBulk();
  }
  $("moreBtn").onclick = function () { loadGallery(true); };

  function galleryCard(v) {
    var clip = !!v.media.clipUrl, name = title(v);
    var pic = el("button", "pic", thumb(v), el("span", "tag tl label", clip ? "Clip" : "Photo"));
    pic.setAttribute("aria-label", (clip ? "Play " : "View ") + name + ", " + day(v) + " " + time(v));
    pic.append(el("span", "tick", icon("check")));
    if (clip) { var t = el("span", "tag br mono", icon("play"), length(v)); t.style.color = "var(--on-stage)"; pic.append(t); }
    pic.onclick = function () { openVisit(v); };

    var share = el("button", "chip label", icon("share")), shareText = el("span");
    share.append(shareText); share.onclick = function () { openShare(v); };
    v.redraw = function () {
      share.hidden = !shareDays; share.setAttribute("aria-pressed", String(!!v.share)); shareText.textContent = v.share ? "Shared" : "Share";
      drawKeep();
    };

    var state = el("span", "state mono"), keep = el("button", "chip label", icon("keep")), keepText = el("span");
    keep.append(keepText);
    function drawKeep() {
      keep.setAttribute("aria-pressed", String(v.keep)); keepText.textContent = v.keep ? "Kept" : "Keep";
      state.className = "state mono" + (v.keep ? " kept" : "");
      var days = Math.ceil((Date.parse(v.purgeAt) - Date.now()) / DAY);
      state.textContent = v.keep ? "Kept" : days > 0 ? "Deletes in " + days + "d" : "Deletes today";
    }
    v.redraw();
    keep.onclick = function () {
      keep.disabled = true;
      send("PUT", "/v1/events/" + encodeURIComponent(v.eventId) + "/keep", { keep: !v.keep }).then(function (n) {
        v.keep = n.keep; v.purgeAt = n.purgeAt; drawKeep(); loadSummary();
        if (want.kept && !v.keep) remove();
      }).catch(function () { toast("Could not change that. Try again."); }).then(function () { keep.disabled = false; });
    };

    // Deleting is for good, so it takes a second press.
    var delText = el("span", "", "Delete"), del = el("button", "del label", icon("trash"), delText), timer;
    function calm() { clearTimeout(timer); del.classList.remove("sure"); delText.textContent = "Delete"; }
    del.setAttribute("aria-label", "Delete " + name + ", " + day(v) + " " + time(v));
    del.onblur = calm;
    del.onclick = function () {
      if (!del.classList.contains("sure")) {
        del.classList.add("sure"); delText.textContent = "Delete for good?";
        del.setAttribute("aria-label", "Press again to delete for good");
        timer = setTimeout(calm, 5000);
        return;
      }
      calm(); del.disabled = true;
      send("DELETE", "/v1/events/" + encodeURIComponent(v.eventId)).then(function () {
        remove(); toast("Deleted"); refresh(true);
      }).catch(function (e) {
        if (e.message === "unknown_event") { remove(); return; } // somebody else was faster
        del.disabled = false; toast("Could not delete it. Try again.");
      });
    };
    function remove() { gone[v.eventId] = true; delete picks[v.eventId]; card.remove(); items = items.filter(function (x) { return x !== v; }); gridNote(); }

    var card = el("article", "card", pic, el("div", "txt",
      el("div", "row between", el("div", "", el("h2", isBird(v) ? "" : "none", name), el("div", "mono", day(v) + " · " + time(v))), state),
      el("div", "acts", el("div", "row", keep, share), del)));
    // While selecting, a press anywhere on the card picks it.
    card.addEventListener("click", function (e) {
      if (!selecting) return;
      e.stopPropagation(); e.preventDefault(); pick(v, e.shiftKey);
    }, true);
    v.card = card; v.remove = remove; v.pic = pic;
    markPick(v);
    return card;
  }

  // ---- select many: keep or delete them together --------------------------
  var selecting = false, picks = {}, lastPick = null, bulkBusy = false, sureTimer;
  function picked() { return items.filter(function (v) { return picks[v.eventId]; }); }
  function markPick(v) {
    var on = selecting && !!picks[v.eventId];
    v.card.classList.toggle("on", on);
    if (selecting) v.pic.setAttribute("aria-pressed", String(on)); else v.pic.removeAttribute("aria-pressed");
  }
  function calmBulk() { clearTimeout(sureTimer); $("bulkDel").classList.remove("sure"); }
  function drawBulk() {
    var list = picked(), n = list.length, all = n > 0 && n === items.length, sure = $("bulkDel").classList.contains("sure");
    var kept = list.filter(function (v) { return v.keep; }).length;
    $("bulk").hidden = !selecting; document.body.classList.toggle("selecting", selecting);
    $("selectBtn").setAttribute("aria-pressed", String(selecting));
    $("bulkCount").textContent = n ? n + " selected" : "Select visits";
    $("bulkAll").textContent = all ? "Select none" : "Select all " + items.length; $("bulkAll").disabled = bulkBusy || !items.length;
    $("bulkKeep").lastElementChild.textContent = n && kept === n ? "Stop keeping" : "Keep"; $("bulkKeep").disabled = bulkBusy || !n;
    $("bulkDel").lastElementChild.textContent = sure ? "Delete " + n + " for good?" + (kept ? " (" + kept + " kept)" : "") : "Delete"; $("bulkDel").disabled = bulkBusy || !n;
  }
  function clearPicks() { picks = {}; lastPick = null; calmBulk(); items.forEach(markPick); drawBulk(); }
  function setSelecting(on) { if (bulkBusy) return; selecting = on; clearPicks(); }
  function pick(v, range) {
    if (bulkBusy) return;
    var on = !picks[v.eventId], from = range && lastPick ? items.indexOf(lastPick) : -1, to = items.indexOf(v);
    if (from < 0) from = to; else on = true; // with Shift: everything in between too
    items.slice(Math.min(from, to), Math.max(from, to) + 1).forEach(function (x) {
      if (on) picks[x.eventId] = true; else delete picks[x.eventId];
      markPick(x);
    });
    lastPick = v; calmBulk(); drawBulk();
  }
  // Fifty at a time, one after the other. What was done stays done if a later part fails.
  function bulkSend(list, action, each) {
    if (!list.length) return Promise.resolve();
    var part = list.slice(0, 50);
    return send("POST", "/v1/events/bulk", { action: action, ids: part.map(function (v) { return v.eventId; }) })
      .then(function (d) { each(part, d); return bulkSend(list.slice(50), action, each); });
  }
  function runBulk(action, each, done) {
    var list = picked();
    bulkBusy = true; calmBulk(); drawBulk();
    bulkSend(list, action, each).then(function () { toast(done(list.length)); }, function () { toast("Not everything worked. Try again with the rest."); })
      .then(function () { bulkBusy = false; drawBulk(); refresh(!!items.length); });
  }
  $("selectBtn").onclick = function () { setSelecting(!selecting); };
  $("bulkDone").onclick = function () { setSelecting(false); $("selectBtn").focus(); };
  $("bulkAll").onclick = function () {
    var on = picked().length < items.length;
    picks = {}; lastPick = null;
    items.forEach(function (v) { if (on) picks[v.eventId] = true; markPick(v); });
    calmBulk(); drawBulk();
  };
  $("bulkKeep").onclick = function () {
    var on = !picked().every(function (v) { return v.keep; });
    runBulk(on ? "keep" : "unkeep", function (part, d) {
      var by = {}; d.items.forEach(function (n) { by[n.eventId] = n; });
      part.forEach(function (v) {
        var n = by[v.eventId];
        if (!n || (want.kept && !n.keep)) return v.remove(); // deleted elsewhere, or no longer in this list
        v.keep = n.keep; v.purgeAt = n.purgeAt; v.redraw(); delete picks[v.eventId]; markPick(v);
      });
    }, function (n) { return on ? plural(n, "visit") + " kept" : plural(n, "visit") + " no longer kept"; });
  };
  $("bulkDel").onclick = function () {
    if (!this.classList.contains("sure")) {
      this.classList.add("sure"); drawBulk();
      clearTimeout(sureTimer); sureTimer = setTimeout(function () { calmBulk(); drawBulk(); }, 5000);
      return;
    }
    runBulk("delete", function (part) { part.forEach(function (v) { v.remove(); }); }, function (n) { return plural(n, "visit") + " deleted"; });
  };
  addEventListener("keydown", function (e) {
    if (e.key === "Escape" && selecting && !document.querySelector("dialog[open]")) setSelecting(false);
  });

  // ---- new visits show up by themselves -----------------------------------
  var gone = {}, lastSeen = null;
  function look(v) { return [v.eventId, v.id.status, v.media.thumbUrl, title(v)].join("|"); } // what a card shows
  function checkNew() {
    if (document.hidden || !$("viewSettings").hidden) return;
    getJson("/v1/events?device=" + DEV + "&limit=12").then(function (d) {
      var now = d.items.map(look).join();
      if (now === lastSeen) return;
      lastSeen = now;
      loadSummary(); loadRecent();
      if (!$("viewGallery").hidden) mergeGallery();
    }).catch(function () {});
  }
  // Bring the first page up to date card by card, so that nothing else on the page is disturbed.
  function mergeGallery() {
    var mine = request;
    getJson(galleryQuery()).then(function (d) {
      if (mine !== request) { lastSeen = null; return; } // the filters changed meanwhile: look again
      // Keep what the reader is looking at where it is.
      var anchor = items.filter(function (v) { return v.card.getBoundingClientRect().top >= 0; })[0];
      var top = anchor && scrollY > 0 ? anchor.card.getBoundingClientRect().top : null;
      var fresh = {}, last = d.items.length && d.items[d.items.length - 1].eventId;
      // Older ones than those shown come with "Load more", unless there is no more after this page.
      var restart = !items.length || !d.nextCursor, end = restart ? "" : items[items.length - 1].eventId;
      d.items.forEach(function (v) {
        fresh[v.eventId] = true;
        if (gone[v.eventId] || v.eventId < end) return;
        var i = 0;
        while (i < items.length && items[i].eventId > v.eventId) i++;
        var old = items[i] && items[i].eventId === v.eventId ? items[i] : null;
        if (old && look(old) === look(v)) return;
        if (old && old.card.contains(document.activeElement)) { lastSeen = null; return; } // in use: next time
        var card = galleryCard(v);
        if (old) { old.card.replaceWith(card); if (anchor === old) anchor = v; items[i] = v; }
        else { $("grid").insertBefore(card, items[i] ? items[i].card : null); items.splice(i, 0, v); }
      });
      // Deleted on another device.
      items = items.filter(function (v) {
        if (fresh[v.eventId] || (d.nextCursor && v.eventId < last)) return true;
        delete picks[v.eventId]; v.card.remove(); return false;
      });
      if (restart) cursor = d.nextCursor;
      gridNote();
      if (top != null && anchor.card.isConnected) scrollBy(0, anchor.card.getBoundingClientRect().top - top);
    }).catch(function () { lastSeen = null; });
  }
  setInterval(checkNew, 10000);
  document.addEventListener("visibilitychange", checkNew);

  // ---- visit viewer: the clip if there is one, else the photo -------------
  function openVisit(v) {
    var media = v.media, name = title(v), at = day(v) + " · " + time(v);
    var showing = media.clipUrl ? "clip" : "photo";
    function render() {
      var m;
      if (showing === "clip") {
        m = el("video"); m.controls = true; m.playsInline = true;
        if (media.stillUrl) m.poster = media.stillUrl;
        m.onerror = function () { if (m.isConnected) $("vWhen").textContent = at + " · the video could not be played"; };
        m.src = media.clipUrl;
        m.play().catch(function (e) { // the browser may refuse to start with sound
          if (e.name === "NotAllowedError") { m.muted = true; m.play().catch(function () {}); }
        });
      } else {
        m = el("img"); m.alt = name + ", " + at; m.src = media.stillUrl || media.thumbUrl || "";
      }
      $("vMedia").replaceChildren(m);
      $("vWhen").textContent = at;
      $("vSwap").hidden = !(media.clipUrl && media.stillUrl);
      $("vSwap").textContent = showing === "clip" ? "Show photo" : "Show clip";
    }
    $("vTitle").textContent = name;
    $("vShare").hidden = !shareDays; $("vShare").onclick = function () { openShare(v); };
    $("vSwap").onclick = function () { showing = showing === "clip" ? "photo" : "clip"; render(); };
    render();
    $("viewer").showModal();
  }
  $("vClose").onclick = function () { $("viewer").close(); };
  $("viewer").addEventListener("click", function (e) { if (e.target === this) this.close(); }); // the backdrop
  $("viewer").addEventListener("close", function () { $("vMedia").replaceChildren(); }); // stops the download

  // ---- share one visit: a public link, no sign-in ---------------------------
  var sharing = null;
  function drawShare(error) {
    var v = sharing, s = v.share, what = v.media.clipUrl ? "clip" : "photo";
    $("sTitle").textContent = s ? "This " + what + " is shared" : "Share this " + what + "?";
    $("sText").textContent = error || (s
      ? "Anyone with the link can open it until " + new Date(s.until).toLocaleDateString([], { month: "long", day: "numeric" }) + "."
      : "Anyone with the link can see it" + (what === "clip" ? " and hear its sound" : "") + ", without signing in, for " + shareDays + " days. They can’t see anything else.");
    $("sUrl").hidden = $("sCopy").hidden = $("sStop").hidden = !s;
    $("sSend").hidden = !s || !navigator.share; $("sMake").hidden = !!s;
    $("sUrl").value = s ? s.url : "";
    if (v.redraw) v.redraw();
  }
  function openShare(v) { sharing = v; drawShare(); $("shareDlg").showModal(); }
  function changeShare(button, method, done) {
    var v = sharing;
    button.disabled = true;
    send(method, "/v1/events/" + encodeURIComponent(v.eventId) + "/share", { tz: Intl.DateTimeFormat().resolvedOptions().timeZone })
      .then(function (r) {
        // The same visit can be on both views.
        items.concat(recent, [v]).forEach(function (x) { if (x.eventId === v.eventId) { x.share = r.share; x.purgeAt = r.purgeAt; if (x.redraw) x.redraw(); } });
        if (sharing === v) drawShare();
        if (done) toast(done);
      }).catch(function () { if (sharing === v) drawShare("That did not work. Try again."); })
      .then(function () { button.disabled = false; });
  }
  $("sMake").onclick = function () { changeShare(this, "PUT"); };
  $("sStop").onclick = function () { changeShare(this, "DELETE", "The link no longer works"); };
  $("sSend").onclick = function () { navigator.share({ title: title(sharing), url: sharing.share.url }).catch(function () {}); };
  $("sCopy").onclick = function () {
    navigator.clipboard.writeText(sharing.share.url).then(function () { $("sCopy").textContent = "Copied"; setTimeout(function () { $("sCopy").textContent = "Copy link"; }, 2000); },
      function () { $("sUrl").select(); });
  };
  $("sUrl").onfocus = function () { this.select(); };
  $("sClose").onclick = function () { $("shareDlg").close(); };
  $("shareDlg").addEventListener("click", function (e) { if (e.target === this) this.close(); });

  // ---- share the app: only people allowed in by Access can open the link ---
  $("shareBtn").onclick = function () {
    var url = location.origin + "/";
    if (navigator.share) { navigator.share({ title: "PerchCam", url: url }).catch(function () {}); return; }
    navigator.clipboard.writeText(url).then(function () { toast("Link copied. Only invited people can open it."); },
      function () { toast("Could not copy the link"); });
  };

  // ---- settings: each press is saved at once --------------------------------
  var set = null, setBusy = false, setTimer;
  function secs(n) { return n < 60 ? n + " s" : n % 60 ? (n / 60).toFixed(1) + " min" : n / 60 + " min"; }
  var CHOICES = {
    motion: [[true, "On"], [false, "Off"]],
    sensitivity: [["low", "Low"], ["medium", "Medium"], ["high", "High"]],
    gapS: [15, 30, 60, 120, 300, 600].map(function (n) { return [n, secs(n)]; }),
    clipS: [[0, "None"]].concat([5, 8, 15, 20].map(function (n) { return [n, secs(n)]; })),
    sound: [[true, "On"], [false, "Off"]]
  };
  function drawSettings(d) {
    set = d;
    document.querySelectorAll("[data-set]").forEach(function (box) {
      var k = box.dataset.set, now = d.camera[k], list = CHOICES[k].slice();
      if (typeof now === "number" && !list.some(function (c) { return c[0] === now; })) { // set some other way
        list.push([now, secs(now)]); list.sort(function (a, b) { return a[0] - b[0]; });
      }
      chips(box, list.map(function (c) { return [String(c[0]), c[1]]; }), String(now), function (v) {
        var pick = list.filter(function (c) { return String(c[0]) === v; })[0][0], change = {};
        if (pick === set.camera[k]) return;
        change[k] = pick; saveSettings(change);
      }, "");
    });
    if (document.activeElement !== $("region")) $("region").value = d.region;
    $("setBox").hidden = false;
    var s = $("setState");
    s.className = "setstate " + (d.waiting ? "wait" : d.reportedAt ? "ok" : "");
    s.textContent = d.waiting ? "Saved. The camera will use this when it next wakes, usually within an hour."
      : d.reportedAt ? "The camera is using these settings." : "The camera has not reported its settings yet.";
  }
  function loadSettings() {
    clearTimeout(setTimer);
    if ($("viewSettings").hidden) return;
    var next = function () { clearTimeout(setTimer); setTimer = setTimeout(loadSettings, 5000); };
    if (setBusy || document.hidden) return next();
    getJson("/v1/devices/" + DEV + "/settings").then(function (d) { if (!setBusy) drawSettings(d); })
      .catch(function () { if (!set) $("setState").textContent = "Could not load the settings."; }).then(next);
  }
  function saveSettings(change, done) {
    if (setBusy) return;
    setBusy = true; // one at a time, so that a late answer cannot undo a newer press
    return send("PUT", "/v1/devices/" + DEV + "/settings", change).then(function (d) { drawSettings(d); if (done) toast(done); })
      .catch(function () { toast("That could not be saved. Try again."); })
      .then(function () { setBusy = false; });
  }
  $("regionForm").onsubmit = function (e) { e.preventDefault(); $("region").blur(); saveSettings({ region: $("region").value }, "Region saved"); };
  $("region").oninput = function () {
    var ok = /^[\\p{L}\\p{M} .,'’()-]*$/u.test(this.value);
    this.setCustomValidity(ok ? "" : "Letters only, for example a state");
  };

  // ---- alerts on this device ----------------------------------------------
  // "off" also when the browser holds a sign-up made with another key, which would get nothing.
  var alerts = { level: "off", key: null, reg: null, sub: null, busy: false, ready: false };
  var ALERTS_TEXT = $("alertText").textContent;
  function drawAlerts(problem) {
    if (problem !== undefined) alerts.problem = problem;
    chips($("alertLevel"), [["off", "Off"], ["new", "New species"], ["birds", "Birds"], ["any", "Any motion"]], alerts.level, pickAlerts, "");
    $("alertLevel").querySelectorAll("button").forEach(function (b) { b.disabled = !alerts.ready || alerts.busy; });
    $("alertText").textContent = alerts.problem || ALERTS_TEXT;
    $("alertTest").hidden = alerts.level === "off"; $("alertTest").disabled = alerts.busy;
  }
  function putAlerts(level) {
    return send("PUT", "/v1/devices/" + DEV + "/alerts", { subscription: alerts.sub.toJSON(), level: level });
  }
  function sameKey(sub, key) {
    var k = sub.options && sub.options.applicationServerKey;
    if (!k) return true; // this browser does not tell
    return btoa(String.fromCharCode.apply(null, new Uint8Array(k))).split("+").join("-").split("/").join("_").split("=").join("") === key;
  }
  function keyBytes(k) {
    return Uint8Array.from(atob(k.split("-").join("+").split("_").join("/")), function (c) { return c.charCodeAt(0); });
  }
  function loadAlerts() {
    if (alerts.busy || alerts.ready) return;
    if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
      var ios = /iPhone|iPad/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
      return drawAlerts(ios ? "On an iPhone or iPad, first add PerchCam to the Home Screen (Share, then Add to Home Screen) and open it from there."
        : "This browser cannot show alerts.");
    }
    if (Notification.permission === "denied") return drawAlerts("Notifications from PerchCam are blocked in this browser’s settings. Allow them there, then reload this page.");
    alerts.busy = true; drawAlerts();
    getJson("/v1/push/key").then(function (d) {
      if (!d.key) throw "Alerts are not set up on the server yet.";
      alerts.key = d.key;
      return navigator.serviceWorker.register("/sw.js");
    }).then(function () { return navigator.serviceWorker.ready; })
      .then(function (reg) { alerts.reg = reg; return reg.pushManager.getSubscription(); })
      .then(function (sub) {
        if (sub && !sameKey(sub, alerts.key)) return sub.unsubscribe().then(function () { return null; });
        return sub;
      }).then(function (sub) {
        alerts.sub = sub;
        return sub ? putAlerts() : { level: "off" };
      }).then(function (d) { alerts.level = d.level; alerts.ready = true; alerts.busy = false; drawAlerts(""); })
      .catch(function (e) { alerts.busy = false; drawAlerts(typeof e === "string" ? e : "Alerts could not be loaded. Reload the page to try again."); });
  }
  function pickAlerts(level) {
    if (alerts.busy || level === alerts.level) return;
    alerts.busy = true;
    // Asking for permission has to come first: browsers allow it only right after a press.
    var ask = level === "off" ? Promise.resolve("granted") : Promise.resolve(Notification.requestPermission());
    drawAlerts();
    ask.then(function (p) {
      if (p !== "granted") throw "Notifications were not allowed, so alerts stay off.";
      return alerts.sub || alerts.reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(alerts.key) });
    }).then(function (sub) {
      alerts.sub = sub;
      return putAlerts(level);
    }).then(function (d) {
      alerts.level = d.level;
      if (level !== "off") return;
      var old = alerts.sub; alerts.sub = null;
      return old.unsubscribe().catch(function () {}); // the server has forgotten it already
    }).catch(function (e) { toast(typeof e === "string" ? e : "That could not be saved. Try again."); })
      .then(function () { alerts.busy = false; drawAlerts(); });
  }
  $("alertTest").onclick = function () {
    var b = this; b.disabled = true;
    send("POST", "/v1/devices/" + DEV + "/alerts/test", { endpoint: alerts.sub.endpoint })
      .then(function () { toast("Sent. It should appear in a few seconds."); }, function () { toast("The test could not be sent."); })
      .then(function () { b.disabled = false; });
  };
  if ("serviceWorker" in navigator) navigator.serviceWorker.addEventListener("message", function (e) {
    if (e.data && typeof e.data.go === "string") { if (location.hash === e.data.go) route(); else location.hash = e.data.go; }
  });
  // An alert was tapped: the visit opens over the gallery.
  function openFromAlert(id) {
    getJson("/v1/events/" + encodeURIComponent(id)).then(function (v) {
      ["viewer", "shareDlg"].forEach(function (d) { if ($(d).open) $(d).close(); });
      openVisit(v);
    }).catch(function () { toast("That visit is no longer there."); });
  }

  // ---- battery history ----------------------------------------------------
  var batt = null, battWant = "day", battPick = null, battTry = 0;
  function volts(mv, n) { return (mv / 1000).toFixed(n || 2) + " V"; }
  function battWhen(ms, full) {
    var d = new Date(ms), t = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    if (!full && batt.range === "day") return d.toLocaleTimeString([], { hour: "numeric" });
    var day = d.toLocaleDateString([], { month: "short", day: "numeric" });
    return full ? day + ", " + t : day;
  }
  function svg(tag, attrs, text) {
    var e = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.keys(attrs).forEach(function (k) { e.setAttribute(k, attrs[k]); });
    if (text != null) e.textContent = text;
    return e;
  }
  function loadBattery() {
    if ($("viewLive").hidden || document.hidden) return;
    var mine = ++battTry;
    $("plot").classList.add("busy");
    getJson("/v1/devices/" + DEV + "/battery?range=" + battWant).then(function (d) {
      if (mine !== battTry) return;
      batt = d; battPick = null; drawBattery();
    }).catch(function () { if (mine === battTry && !batt) $("battNote").textContent = "The battery history could not be loaded."; })
      .then(function () { if (mine === battTry) $("plot").classList.remove("busy"); });
  }
  // Midnights, or every 6 hours for one day, in local time.
  function battTicks(wide) {
    var out = [], d = new Date(batt.from), day = batt.range === "day", skip = batt.range === "month" ? (wide ? 5 : 10) : wide ? 1 : 2;
    d.setMinutes(0, 0, 0);
    if (day) { d.setHours(Math.floor(d.getHours() / 6) * 6); } else d.setHours(0);
    while (+d <= batt.to) {
      if (+d >= batt.from) out.push(+d);
      if (day) d.setHours(d.getHours() + 6); else d.setDate(d.getDate() + skip);
    }
    return out;
  }
  function drawBattery() {
    chips($("battRange"), [["day", "Day"], ["week", "Week"], ["month", "Month"]], battWant, function (r) { battWant = r; drawBattRange(); loadBattery(); }, "");
    var box = $("plot"), ps = batt.points, W = box.clientWidth, H = box.clientHeight;
    box.textContent = "";
    $("battKey").hidden = !ps.some(function (p) { return p.charging; });
    $("battTable").hidden = !ps.length; box.hidden = !ps.length;
    if (!ps.length) { $("battNow").textContent = "No readings"; $("battNote").textContent = "The camera has not checked in during this time."; return; }
    if (!W) return;
    var end = ps[ps.length - 1], first = ps[0], diff = Math.round((end.mv - first.mv) / 10) * 10;
    $("battNow").textContent = volts(end.mv);
    $("battNote").textContent = (!diff ? "About the same as " : (diff > 0 ? "Up " : "Down ") + volts(Math.abs(diff)) + " since ") + battWhen(first.at, true);
    // At least 0.2 V tall, so that small wobbles look small.
    var lo = Infinity, hi = -Infinity;
    ps.forEach(function (p) { lo = Math.min(lo, p.mv); hi = Math.max(hi, p.mv); });
    lo = Math.floor(lo / 50) * 50; hi = Math.ceil(hi / 50) * 50;
    while (hi - lo < 200) { lo -= 50; if (hi - lo < 200 && hi < 4200) hi += 50; }
    var step = hi - lo > 600 ? 200 : hi - lo > 300 ? 100 : 50, L = 52, R = 8, T = 10, B = 26;
    lo = Math.floor(lo / step) * step;
    var x = function (t) { return L + (t - batt.from) / (batt.to - batt.from) * (W - L - R); };
    var y = function (mv) { return T + (hi - mv) / (hi - lo) * (H - T - B); };
    var s = svg("svg", { "aria-hidden": "true" }), half = batt.stepS * 500;
    ps.forEach(function (p, i) { // neighbors join into one band
      if (!p.charging || (i && ps[i - 1].charging && joined(i))) return;
      var j = i; while (j + 1 < ps.length && ps[j + 1].charging && joined(j + 1)) j++;
      var a = Math.max(x(p.at - half), L), b = Math.min(x(ps[j].at + half), W - R);
      s.append(svg("rect", { "class": "power", x: a, y: T, width: Math.max(b - a, 2), height: H - T - B }));
    });
    function joined(i) { return ps[i].at - ps[i - 1].at < Math.max(6 * 3600000, batt.stepS * 2500); } // longer: the camera was out of touch
    for (var v = lo; v <= hi; v += step) {
      s.append(svg("line", { "class": "grid0", x1: L, x2: W - R, y1: y(v), y2: y(v) }), svg("text", { x: L - 8, y: y(v) + 4, "text-anchor": "end" }, volts(v)));
    }
    battTicks(W > 560).forEach(function (t) {
      if (x(t) > L + 14 && x(t) < W - R - 14) s.append(svg("text", { x: x(t), y: H - 6, "text-anchor": "middle" }, battWhen(t)));
    });
    var path = "";
    ps.forEach(function (p, i) { path += (i && joined(i) ? "L" : "M") + x(p.at).toFixed(1) + " " + y(p.mv).toFixed(1); });
    s.append(svg("path", { "class": "volt", d: path }));
    ps.forEach(function (p, i) { // a reading with no neighbors has no line
      if (i === ps.length - 1 || ((!i || !joined(i)) && !joined(i + 1))) s.append(svg("circle", { "class": "pt", cx: x(p.at), cy: y(p.mv), r: 5 }));
    });
    var hair = svg("line", { "class": "hair", y1: T, y2: H - B }), dot = svg("circle", { "class": "pt", r: 5 }), tip = el("div", "tip");
    s.append(hair, dot); box.append(s, tip); tip.setAttribute("role", "status");
    batt.show = function (i) {
      battPick = i; var on = i != null;
      hair.style.display = dot.style.display = on ? "" : "none"; tip.hidden = !on;
      if (!on) return;
      var p = ps[i], px = x(p.at);
      hair.setAttribute("x1", px); hair.setAttribute("x2", px); dot.setAttribute("cx", px); dot.setAttribute("cy", y(p.mv));
      tip.textContent = ""; tip.append(el("b", "", volts(p.mv, 3)), el("span", "", battWhen(p.at, true)), el("span", "", plural(p.checkIns, "check-in") + (p.charging ? " · charging" : "")));
      tip.style.left = Math.min(Math.max(px + (px > W / 2 ? -tip.offsetWidth - 12 : 12), 0), W - tip.offsetWidth) + "px";
    };
    batt.near = function (px) {
      var best = 0; ps.forEach(function (p, i) { if (Math.abs(x(p.at) - px) < Math.abs(x(ps[best].at) - px)) best = i; }); return best;
    };
    batt.show(battPick != null && battPick < ps.length ? battPick : null);
    if ($("battTable").open) drawBattTable();
  }
  function drawBattRange() {
    $("battRange").querySelectorAll("button").forEach(function (b, i) { b.setAttribute("aria-pressed", String(["day", "week", "month"][i] === battWant)); });
  }
  function drawBattTable() {
    var t = el("table"), head = el("tr"), body = el("tbody");
    ["Time", "Battery", "Check-ins"].forEach(function (h) { var c = el("th", "", h); c.scope = "col"; head.append(c); });
    batt.points.slice().reverse().forEach(function (p) {
      body.append(el("tr", "", el("td", "", battWhen(p.at, true)), el("td", "", volts(p.mv, 3) + (p.charging ? ", charging" : "")), el("td", "", String(p.checkIns))));
    });
    t.append(el("thead", "", head), body);
    var box = $("battTable").querySelector(".rows"); box.textContent = ""; box.append(t);
  }
  $("battTable").addEventListener("toggle", function () { if (this.open && batt) drawBattTable(); });
  ["pointermove", "pointerdown"].forEach(function (n) {
    $("plot").addEventListener(n, function (e) { if (batt && batt.show) batt.show(batt.near(e.clientX - this.getBoundingClientRect().left)); });
  });
  $("plot").addEventListener("pointerleave", function (e) { if (e.pointerType === "mouse" && batt && batt.show) batt.show(null); });
  $("plot").addEventListener("blur", function () { if (batt && batt.show) batt.show(null); });
  $("plot").addEventListener("keydown", function (e) {
    if (!batt || !batt.show || !batt.points.length) return;
    var last = batt.points.length - 1, i = battPick;
    if (e.key === "ArrowLeft") i = i == null ? last : Math.max(i - 1, 0);
    else if (e.key === "ArrowRight") i = i == null ? last : Math.min(i + 1, last);
    else return;
    e.preventDefault(); batt.show(i);
  });
  addEventListener("resize", function () { if (batt && !$("viewLive").hidden) drawBattery(); });
  setInterval(function () { if (battPick == null) loadBattery(); }, 60000);
  document.addEventListener("visibilitychange", function () { if (battPick == null) loadBattery(); });

  // ---- views and boot -----------------------------------------------------
  function refresh(keepGrid) { loadSummary(); loadRecent(); if (!keepGrid && !$("viewGallery").hidden) loadGallery(false); }
  function route() {
    if (location.hash.indexOf("#visit=") === 0) {
      var id = decodeURIComponent(location.hash.slice(7));
      history.replaceState(null, "", location.pathname + location.search + "#gallery");
      openFromAlert(id);
    }
    var view = location.hash === "#gallery" ? "Gallery" : location.hash === "#settings" ? "Settings" : "Live";
    if (view !== "Gallery" && selecting) setSelecting(false);
    if (view !== "Live" && watching) setWatching(false); // the picture is out of sight, so let the camera sleep
    ["Live", "Gallery", "Settings"].forEach(function (v) {
      $("view" + v).hidden = v !== view;
      if (v === view) $("nav" + v).setAttribute("aria-current", "page"); else $("nav" + v).removeAttribute("aria-current");
    });
    document.title = { Live: "Feeder Live", Gallery: "Photos & Clips", Settings: "Settings" }[view] + " · PerchCam";
    scrollTo(0, 0);
    refresh(); loadSettings(); loadBattery(); if (view === "Settings") loadAlerts();
  }
  $("deviceName").textContent = DEVICE;
  function tickClock() { $("clock").textContent = new Date().toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); }
  tickClock(); setInterval(tickClock, 10000);
  loadStatus(); setInterval(function () { if (!document.hidden) loadStatus(); }, STATUS_MS);
  addEventListener("hashchange", route);
  drawFilters(); route();
  pollFrame(); // show the last picture, marked with its age
})();
</script>
</body>
</html>`;
