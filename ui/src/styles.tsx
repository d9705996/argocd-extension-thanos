import * as React from 'react';

// Surfaces follow Argo CD's own palette per theme (.theme-light / .theme-dark
// wrap the whole UI): white cards on gray in light, #303237-family in dark.
const CSS = `
.thd { padding: 20px 24px 48px; font-size: 13px; line-height: 1.4; }
.thd--embedded { padding: 16px 16px 48px; }
.theme-light .thd, .theme-light .thv { color: #495763; }
.theme-dark .thd, .theme-dark .thv { color: #dee6eb; }
.theme-light .thd { --page: #f4f6f7; --card: #fff; --card-border: #dee6eb; --line: #eef2f4; --line-strong: #dee6eb; --muted: #6d7f8b; --hover: #f5f7f8; --input: #fff; --track: #eef2f4; --shadow: 0 1px 2px rgba(0,0,0,.06); }
.theme-dark .thd { --page: #141517; --card: #1e1f23; --card-border: #303237; --line: #2a2c31; --line-strong: #3a3d44; --muted: #8fa4b1; --hover: #26282d; --input: #26282d; --track: #2f3238; --shadow: none; }

/* header */
.thd-head { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.thd-head__title { font-size: 20px; font-weight: 600; margin: 0; display: flex; align-items: center; gap: 10px; }
.thd-head__icon { width: 32px; height: 32px; border-radius: 8px; background: rgba(109,65,161,.16); color: #8a63c7; display: inline-flex; align-items: center; justify-content: center; font-size: 15px; }
.thd-head__meta { color: var(--muted); font-size: 12px; }

/* cards */
.thd-card { background: var(--card); border: 1px solid var(--card-border); border-radius: 8px; box-shadow: var(--shadow); }
.thd-card__head { display: flex; align-items: center; gap: 10px; padding: 14px 16px 10px; }
.thd-card__title { font-size: 14px; font-weight: 600; margin: 0; }
.thd-card__sub { color: var(--muted); font-size: 12px; }
.thd-card__body { padding: 0 16px 14px; }
.thd-card__body--flush { padding: 0 0 4px; }

/* filter bar */
.thd-filterbar { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px 12px; padding: 12px 14px; margin-bottom: 16px; }
.thd-field { display: flex; flex-direction: column; gap: 4px; flex: 1 1 120px; min-width: 110px; }
.thd-field--grow { flex: 2 1 200px; min-width: 180px; }
.thd-field__label { font-size: 10px; font-weight: 600; letter-spacing: .06em; text-transform: uppercase; color: var(--muted); }
.thd .thd-control { background: var(--input) !important; color: inherit !important; border: 1px solid var(--line-strong) !important; border-radius: 6px !important; padding: 6px 10px !important; font-size: 13px !important; height: 32px !important; margin: 0 !important; width: 100% !important; box-sizing: border-box; box-shadow: none !important; }
.thd .thd-control:focus { border-color: #0DADEA !important; outline: none; }
.thd .thd-control--active { border-color: #0DADEA !important; }
.thd-search { position: relative; }
.thd-search i { position: absolute; left: 10px; top: 9px; color: var(--muted); font-size: 12px; }
.thd .thd-search .thd-control { padding-left: 30px !important; }

/* buttons, tabs */
.thd-btn { display: inline-flex; align-items: center; gap: 6px; height: 32px; background: var(--input); color: inherit; border: 1px solid var(--line-strong); border-radius: 6px; padding: 0 12px; cursor: pointer; font-size: 13px; white-space: nowrap; }
.thd-btn:hover { border-color: #0DADEA; }
.thd-btn:disabled { opacity: .5; cursor: default; }
.thd-btn--link { background: none; border-color: transparent; color: #0DADEA; padding: 0 6px; }
.thd-tabs { display: flex; gap: 2px; margin-bottom: 16px; border-bottom: 1px solid var(--line-strong); }
.thd-tab { background: none; border: 0; border-bottom: 2px solid transparent; color: inherit; opacity: .7; padding: 8px 14px; margin-bottom: -1px; cursor: pointer; font-size: 13px; font-weight: 600; }
.thd-tab:hover { opacity: 1; }
.thd-tab--active { border-bottom-color: #0DADEA; opacity: 1; }
.thd-tab__count { margin-left: 6px; font-size: 11px; background: rgba(233,109,118,.18); color: #E96D76; border-radius: 9px; padding: 1px 7px; }
.thd-tab__count--neutral { background: var(--hover); color: inherit; border: 1px solid var(--line-strong); }
.thd-seg { display: inline-flex; background: var(--card); border: 1px solid var(--card-border); border-radius: 6px; overflow: hidden; }
.thd-seg button { background: none; border: 0; color: inherit; padding: 5px 12px; cursor: pointer; font-size: 12px; opacity: .75; }
.thd-seg button + button { border-left: 1px solid var(--card-border); }
.thd-seg .thd-seg--on { background: rgba(13,173,234,.15); color: #0DADEA; opacity: 1; font-weight: 600; }

/* KPI tiles */
.thd-kpis { display: grid; grid-template-columns: minmax(260px, 1.5fr) repeat(4, minmax(150px, 1fr)); gap: 12px; margin-bottom: 16px; }
.thd-kpi { padding: 14px 16px; display: flex; flex-direction: column; }
.thd-kpi__label { font-size: 12px; color: var(--muted); margin-bottom: 8px; display: flex; align-items: center; gap: 6px; }
.thd-kpi__value { font-size: 30px; font-weight: 600; line-height: 1; }
.thd-kpi__of { font-size: 15px; font-weight: 400; color: var(--muted); }
.thd-kpi__detail { font-size: 12px; color: var(--muted); margin-top: auto; padding-top: 10px; }
.thd-hero__value { font-size: 48px; font-weight: 600; line-height: 1; display: flex; align-items: center; gap: 10px; margin-bottom: 12px; }

/* layout */
.thd-grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-bottom: 16px; }
.thd-stack > * + * { margin-top: 16px; }
@media (max-width: 1200px) { .thd-kpis { grid-template-columns: repeat(2, 1fr); } .thd-grid2 { grid-template-columns: 1fr; } }

/* marks */
.thd-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; flex: none; }
.thd-meter { height: 6px; border-radius: 3px; overflow: hidden; background: var(--track); }
.thd-meter__fill { height: 100%; border-radius: 3px; }
.thd-bar { display: flex; gap: 2px; height: 8px; min-width: 120px; }
.thd-bar__seg { min-width: 3px; border-radius: 2px; }
.thd-legend { display: inline-flex; gap: 12px; font-size: 12px; color: var(--muted); }
.thd-legend__item { display: inline-flex; align-items: center; gap: 5px; }
.thd-legend__swatch { width: 10px; height: 10px; border-radius: 2px; }

/* horizontal bar list (top policies, namespaces) */
.thd-hlist { display: flex; flex-direction: column; gap: 4px; }
.thd-hrow { display: grid; grid-template-columns: minmax(140px, 38%) 1fr 64px; align-items: center; gap: 12px; padding: 6px 8px; border-radius: 6px; cursor: default; }
.thd-hrow--click { cursor: pointer; }
.thd-hrow:hover { background: var(--hover); }
.thd-attn { display: flex; flex-direction: column; }
.thd-attn__row { display: grid; grid-template-columns: 18px minmax(120px, 30%) 1fr; align-items: center; gap: 10px; padding: 8px; border-bottom: 1px solid var(--line); }
.thd-attn__row > .fa { font-size: 14px; text-align: center; }
.thd-attn__name { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.thd-attn__issues { display: flex; flex-wrap: wrap; gap: 6px; justify-content: flex-end; }
.thd-issue { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; padding: 2px 9px; border-radius: 10px; background: var(--hover); border: 1px solid var(--line-strong); white-space: nowrap; }
.thd-attn__ok { padding: 10px 8px 2px; font-size: 13px; }
.thd-attn .thd-btn--link { align-self: flex-start; margin-top: 6px; }
.thd-table--compact td, .thd-table--compact th { padding-top: 7px; padding-bottom: 7px; }
.thd-row--click { cursor: pointer; }
.thd-row--click:hover { background: var(--hover); }
.thd-row--on { background: rgba(13,173,234,.10); }
.thd-hrow__name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.thd-hrow__sub { color: var(--muted); font-size: 11px; }
.thd-hrow__track { height: 10px; background: var(--track); border-radius: 0 4px 4px 0; }
.thd-hrow__fill { height: 10px; border-radius: 0 4px 4px 0; min-width: 2px; }
.thd-hrow__value { text-align: right; font-variant-numeric: tabular-nums; font-weight: 600; }

/* tables */
.thd-table { width: 100%; border-collapse: collapse; color: inherit; }
.thd-table th { text-align: left; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: .04em; font-size: 10px; padding: 8px 12px; border-bottom: 1px solid var(--line-strong); white-space: nowrap; user-select: none; }
.thd-table th.thd-sortable { cursor: pointer; }
.thd-table th.thd-sortable:hover { color: inherit; }
.thd-table td { padding: 10px 12px; border-bottom: 1px solid var(--line); vertical-align: middle; }
.thd-table tbody tr:last-child td { border-bottom: 0; }
.thd-table tbody tr:hover { background: var(--hover); }
.thd-num { font-variant-numeric: tabular-nums; white-space: nowrap; }
.thd-right { text-align: right !important; }
.thd-muted { color: var(--muted); font-size: 12px; }
.thd-link { color: #0DADEA; text-decoration: none; cursor: pointer; font-weight: 500; }
.thd-link:hover { text-decoration: underline; }
.thd-tag { display: inline-block; border-radius: 4px; padding: 1px 7px; font-size: 11px; background: var(--hover); border: 1px solid var(--line-strong); white-space: nowrap; }
.thd-sev { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 600; text-transform: capitalize; white-space: nowrap; }
.thd-compliance { display: inline-flex; align-items: center; gap: 8px; justify-content: flex-end; }

/* drawer */
.thd-drawer__backdrop { position: fixed; inset: 0; background: rgba(0,0,0,.4); z-index: 2000; }
.thd-drawer { position: fixed; top: 0; right: 0; bottom: 0; width: min(760px, 92vw); z-index: 2001; overflow-y: auto; background: var(--page); border-left: 1px solid var(--card-border); box-shadow: -8px 0 24px rgba(0,0,0,.25); animation: thd-slide .18s ease-out; }
@keyframes thd-slide { from { transform: translateX(40px); opacity: 0; } to { transform: none; opacity: 1; } }
.thd-drawer__head { position: sticky; top: 0; z-index: 1; background: var(--page); padding: 18px 22px 14px; border-bottom: 1px solid var(--line-strong); }
.thd-drawer__title { font-size: 18px; font-weight: 600; margin: 0 0 2px; }
.thd-drawer__close { position: absolute; top: 14px; right: 16px; background: none; border: 0; color: inherit; font-size: 18px; cursor: pointer; opacity: .7; }
.thd-drawer__close:hover { opacity: 1; }
.thd-drawer__body { padding: 16px 22px 40px; }
.thd-drawer__body > section + section { margin-top: 20px; }
.thd-h5 { font-size: 11px; font-weight: 700; letter-spacing: .06em; text-transform: uppercase; color: var(--muted); margin: 0 0 8px; }
.thd-tags { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-top: 8px; }
.thd-stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; }
.thd-stat { padding: 10px 12px; }
.thd-stat__value { font-size: 20px; font-weight: 600; }
.thd-code-block { font-family: Menlo, Consolas, monospace; font-size: 12px; line-height: 1.5; background: var(--hover); border: 1px solid var(--line-strong); border-radius: 6px; padding: 10px 12px; white-space: pre-wrap; word-break: break-word; margin: 6px 0 0; max-height: 420px; overflow: auto; }
.thd-rule { padding: 10px 12px; }
.thd-rule + .thd-rule { margin-top: 8px; }
.thd-kv { display: grid; grid-template-columns: 140px 1fr; gap: 6px 12px; font-size: 13px; }
.thd-kv dt { color: var(--muted); }
.thd-kv dd { margin: 0; word-break: break-word; }
.thd-list-row { display: flex; align-items: center; gap: 10px; padding: 8px 12px; border-bottom: 1px solid var(--line); }
.thd-list-row:last-child { border-bottom: 0; }

/* violations */
.thd-group { margin-bottom: 10px; }
.thd-group__head { border-radius: 8px; display: flex; align-items: center; gap: 10px; padding: 12px 14px; cursor: pointer; user-select: none; }
.thd-group__head:hover { background: var(--hover); }
.thd-group__body { border-top: 1px solid var(--line-strong); }

/* states */
.thd-notice { display: flex; gap: 8px; align-items: center; border-radius: 6px; padding: 8px 12px; margin-bottom: 16px; font-size: 12px; background: rgba(244,192,48,.12); border: 1px solid rgba(244,192,48,.45); }
.thd-error { border-radius: 6px; padding: 8px 12px; margin-bottom: 16px; color: #E96D76; background: rgba(233,109,118,.1); border: 1px solid rgba(233,109,118,.5); }
.thd-empty { padding: 40px 24px; text-align: center; color: var(--muted); }
.thd-empty i { font-size: 28px; display: block; margin-bottom: 10px; opacity: .6; }
.thd-progress { height: 2px; background: rgba(13,173,234,.2); margin-bottom: 12px; border-radius: 1px; overflow: hidden; }
.thd-progress__fill { height: 100%; background: #0DADEA; transition: width .2s; }

/* resource tab and status panel flyout */
.thd.thd--panel { padding: 0 0 24px; }
.thd--panel .thd--panel { padding: 0; }
.thd-panel-head { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 14px; padding: 10px 14px; margin-bottom: 12px; }
.thd-panel-head__compliance { display: flex; flex-direction: column; gap: 4px; padding-right: 14px; border-right: 1px solid var(--line-strong); }
.thd-panel-head__chips { display: flex; flex-wrap: wrap; gap: 6px; }
.thd-chip { display: inline-flex; align-items: center; gap: 2px; height: 26px; border: 1px solid var(--line-strong); background: var(--input); color: inherit; border-radius: 13px; padding: 0 10px; cursor: pointer; font-size: 12px; text-transform: capitalize; }
.thd-chip:hover { border-color: #0DADEA; }
.thd-chip--on { background: rgba(13,173,234,.15); border-color: #0DADEA; color: #0DADEA; font-weight: 600; }
.thd-chip__n { margin-left: 4px; opacity: .75; font-variant-numeric: tabular-nums; }
.thd-msg { white-space: pre-wrap; word-break: break-word; }
.thd-msg--clamp { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.thd-msg--toggle { cursor: pointer; }
.thd-msg--toggle:hover { color: #0DADEA; }
.thd-table tr.thd-subhead td { background: var(--hover); padding: 8px 12px; border-bottom: 1px solid var(--line-strong); }
.thd-table tbody tr.thd-subhead:hover { background: none; }

/* sticky table headers on long lists (cards must not clip them) */
.thd-table th { position: sticky; top: 0; z-index: 1; background: var(--card); }

/* compact / responsive */
.thd-toolbar { display: flex; align-items: center; gap: 10px 12px; margin-bottom: 12px; flex-wrap: wrap; }
.thd-switch { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--muted); cursor: pointer; user-select: none; white-space: nowrap; }
.thd-switch input { margin: 0; cursor: pointer; }
@media (max-width: 1400px) {
  .thd-kpis { grid-template-columns: repeat(4, 1fr); }
  .thd-hero__value { font-size: 40px; }
}
@media (max-width: 900px) {
  .thd { padding: 14px 12px 40px; }
  .thd-kpis { grid-template-columns: repeat(2, 1fr); gap: 8px; }
  .thd-kpi { padding: 10px 12px; }
  .thd-kpi__value { font-size: 24px; }
  .thd-hero__value { font-size: 32px; margin-bottom: 8px; }
  .thd-head { flex-wrap: wrap; }
  .thd-field, .thd-field--grow { flex: 1 1 140px; }
  .thd-tabs { overflow-x: auto; }
  .thd-tab { padding: 8px 10px; white-space: nowrap; }
  .thd-card__body--flush, .thd-group__body { overflow-x: auto; }
  .thd-table th, .thd-table td { padding: 8px; }
  .thd-hrow { grid-template-columns: minmax(100px, 40%) 1fr 52px; gap: 8px; }
  .thd-stats { grid-template-columns: repeat(2, 1fr); }
  .thd-kv { grid-template-columns: 110px 1fr; }
  .thd-legend { display: none; }
}

/* series colors: validated categorical palette, stepped per theme */
.theme-light .thd, .theme-light .thv { --s1: #257de0; --s2: #f47230; --s3: #00b894; --s4: #f2a600; --s5: #ee7fac; --s6: #008a17; --s7: #6a4ce2; --s8: #ec4647; --other: #8f9ba5; --ref: #6d7f8b; }
.theme-dark .thd, .theme-dark .thv { --s1: #338ced; --s2: #e76624; --s3: #00a888; --s4: #d28e05; --s5: #e24d8b; --s6: #0aac23; --s7: #9887ef; --s8: #eb6263; --other: #7d8a94; --ref: #8fa4b1; }

/* charts */
.thd-charts { display: grid; grid-template-columns: repeat(auto-fill, minmax(460px, 1fr)); gap: 12px; }
.thd-chart { padding: 12px 14px 10px; position: relative; }
.thd-chart__head { display: flex; align-items: baseline; gap: 8px; margin-bottom: 6px; }
.thd-chart__title { font-size: 13px; font-weight: 600; margin: 0; }
.thd-chart__sub { color: var(--muted); font-size: 11px; }
.thd-chart svg { display: block; width: 100%; overflow: visible; }
.thd-chart svg text { fill: var(--muted); font-size: 10px; font-variant-numeric: tabular-nums; }
.thd-chart .thd-grid { stroke: var(--line); stroke-width: 1; }
.thd-chart .thd-axis { stroke: var(--line-strong); stroke-width: 1; }
.thd-chart .thd-line { fill: none; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
.thd-chart .thd-line--dim { opacity: .25; }
.thd-chart .thd-ref { fill: none; stroke: var(--ref); stroke-width: 1.5; stroke-dasharray: 5 4; }
.thd-chart .thd-sync { stroke: #8a63c7; stroke-width: 1; stroke-dasharray: 2 3; }
.thd-chart .thd-sync-flag { fill: #8a63c7; cursor: pointer; }
.thd-chart .thd-cross { stroke: var(--muted); stroke-width: 1; }
.thd-chart .thd-dot { stroke: var(--card); stroke-width: 2; }
.thd-chart__empty { height: 160px; display: flex; align-items: center; justify-content: center; color: var(--muted); font-size: 12px; }
.thd-tip { position: absolute; z-index: 5; pointer-events: none; min-width: 170px; max-width: 320px; background: var(--card); border: 1px solid var(--line-strong); border-radius: 6px; box-shadow: 0 4px 14px rgba(0,0,0,.18); padding: 8px 10px; font-size: 12px; }
.thd-tip__time { color: var(--muted); margin-bottom: 4px; }
.thd-tip__row { display: grid; grid-template-columns: 10px auto 1fr; align-items: center; gap: 6px; line-height: 18px; }
.thd-tip__val { font-weight: 600; font-variant-numeric: tabular-nums; }
.thd-tip__name { color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.thd-swatch { width: 10px; height: 3px; border-radius: 2px; display: inline-block; }
.thd-swatch--ref { height: 0; border-top: 2px dashed var(--ref); }
.thd-chart__legend { display: flex; flex-wrap: wrap; gap: 4px 12px; margin-top: 6px; font-size: 11px; color: var(--muted); }
.thd-chart__legend button { background: none; border: 0; padding: 0; color: inherit; cursor: pointer; display: inline-flex; align-items: center; gap: 5px; font-size: 11px; max-width: 240px; }
.thd-chart__legend button span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.thd-chart__legend button:hover { color: inherit; text-decoration: underline; }
.thd-chart__legend .thd-off { opacity: .4; }
.thd-chart__foot { display: flex; gap: 10px; align-items: center; margin-top: 4px; font-size: 11px; }

/* usage meter in tables: used / request, limit marker */
.thd-usage { display: flex; flex-direction: column; gap: 3px; min-width: 120px; }
.thd-usage__nums { display: flex; justify-content: space-between; gap: 8px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.thd-usage__bar { position: relative; height: 6px; background: var(--track); border-radius: 3px; }
.thd-usage__fill { position: absolute; left: 0; top: 0; bottom: 0; border-radius: 3px; }
.thd-usage__limit { position: absolute; top: -2px; bottom: -2px; width: 2px; background: var(--muted); }

/* alert timeline */
.thd-tl { display: grid; grid-template-columns: minmax(180px, 28%) 1fr; align-items: center; gap: 0 12px; }
.thd-tl__name { padding: 6px 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; }
.thd-tl__track { position: relative; height: 14px; background: var(--track); border-radius: 3px; }
.thd-tl__seg { position: absolute; top: 0; bottom: 0; border-radius: 3px; min-width: 3px; }
.thd-tl__sync { position: absolute; top: -4px; bottom: -4px; width: 0; border-left: 1px dashed #8a63c7; }
.thd-tl__axis { display: flex; justify-content: space-between; color: var(--muted); font-size: 10px; margin-top: 4px; }

/* verdicts */
.thd-verdict { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 600; white-space: nowrap; }
.thd-delta { font-size: 11px; font-variant-numeric: tabular-nums; }
.thd .thd-select { width: auto !important; min-width: 200px; }
@media (max-width: 900px) { .thd-charts { grid-template-columns: 1fr; } .thd-tl { grid-template-columns: 1fr; } }
`;

export function DashboardStyles() {
  return <style>{CSS}</style>;
}
