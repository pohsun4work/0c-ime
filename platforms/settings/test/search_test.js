// 設定搜尋的比對、分組與標示（#363，ui/search.js）：node --test platforms/settings/test/
// 由 scripts/test_release.py 在有 node 時執行。
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');

globalThis.window = globalThis;
require('../ui/search.js');
const S = window.ZcSearch;

const VALUE = { neural: '神經選字', statistical: '統計引擎', before: '游標前方', after: '游標後方' };
const toggle = {
  key: 'toggle-key', label: '中英切換鍵', description: '單按哪個 Shift 切換注音和英文。', values: ['right', 'both', 'left', 'none'], value: 'both',
  value_labels: { right: '右 Shift', both: '左右 Shift', left: '左 Shift', none: '不用 Shift' },
  value_hints: { none: '改按 Ctrl＋空白鍵，或點工作列的「中／英」切換。' }, keywords: ['中文', '快速鍵', '熱鍵'],
};
const tap = {
  key: 'shift-tap-ms', label: '單按 Shift 的時限', description: '多快放開 Shift 才算單按；常切不過去就調長，常誤切就調短。',
  values: ['200', '300', '400', '500', '600'], value: '300', value_labels: { 200: '0.2 秒', 300: '0.3 秒', 400: '0.4 秒', 500: '0.5 秒', 600: '0.6 秒' },
  disabled: true, disabled_reason: '不用 Shift 切換時不作用', disabled_by: 'toggle-key', keywords: ['中英切換', '延遲', '靈敏度', '誤觸'],
};
const selection = { key: 'selection', label: '選字方式', description: '決定候選字順序的方法。', values: ['neural', 'statistical'], value: 'neural',
  value_hints: { neural: '依前文重新排序候選，需要載入模型。', statistical: '只看詞頻和你的個人詞庫，不載入模型。' }, keywords: ['AI', '智慧'] };
const cursor = { key: 'candidate-cursor', label: '修改字詞的位置', description: '開候選窗時，修改游標前方還是後方的字詞。', values: ['before', 'after'], value: 'after',
  value_hints: { before: '橫排文字時是游標左邊的字詞。', after: '橫排文字時是游標右邊的字詞；游標在句尾時改前方的詞。' }, keywords: ['選字', '前面', '後面'] };
const layout = {
  key: 'candidate-layout', label: '選字排列', description: '候選字的排列方式。', values: ['vertical', 'grid', 'horizontal'], value: 'vertical',
  value_labels: { vertical: '直排', grid: '多排', horizontal: '橫排' }, value_hints: { grid: '每排五個；選字鍵是 1 2 3 4 q w e r a s 時每排四個。' },
  keywords: ['候選窗', '直式', '橫式', '垂直', '水平'],
};
const size = {
  key: 'candidate-size', label: '候選字大小', description: '候選窗的字放大，選字鍵、附註和頁碼一起變大。', values: ['standard', 'large', 'extra-large'], value: 'standard',
  value_labels: { standard: '標準', large: '大', 'extra-large': '特大' }, keywords: ['字體', '字型', '字級', '看不清楚', '老花眼', 'Font'],
};
const esc = { key: 'esc-clear', label: '按 Esc 清除整段組字', description: '關閉時 Esc 只清除還沒打完的注音，已組好的字保留。', values: ['on', 'off'], value: 'on',
  keywords: ['取消', 'Escape', '刪除'] };
const candidateSpace = { key: 'candidate-space', label: '候選窗的空白鍵', description: '候選窗開啟時按空白鍵。', values: ['page', 'select'], value: 'page',
  value_labels: { page: '下一頁', select: '選取候選字' }, keywords: ['Space', '空格', '翻頁'] };
const shiftSpace = {
  key: 'shift-space', label: 'Shift＋空白', description: '切換全半形時也包含英文與數字。', values: ['disabled', 'fullwidth', 'space', 'single'], value: 'disabled',
  value_labels: { disabled: '不使用', fullwidth: '切換全半形', space: '插入空白', single: '開單字候選' }, keywords: ['Space', '空格'],
};

const PAGES = ['overview', 'mode', 'candidates', 'keyboard', 'vocab', 'models', 'update', 'troubleshoot', 'about'];
// 傳進來的順序故意跟側邊欄不同（鍵盤與符號排在中英切換前面）：分組要照 PAGES。
const entries = [
  S.itemEntry(shiftSpace, 'keyboard', VALUE), S.itemEntry(toggle, 'mode', VALUE), S.itemEntry(tap, 'mode', VALUE),
  S.itemEntry(selection, 'candidates', VALUE), S.itemEntry(cursor, 'candidates', VALUE), S.itemEntry(layout, 'candidates', VALUE),
  S.itemEntry(size, 'candidates', VALUE), S.itemEntry(esc, 'candidates', VALUE), S.itemEntry(candidateSpace, 'candidates', VALUE),
  { id: 'page:update', kind: 'page', page: 'update', label: '更新', description: '檢查有沒有新版，下載並安裝。', keywords: ['版本', '自動更新', '升級'], options: [], value: '' },
];
const keys = (found) => found.results.map((r) => r.entry.key || r.entry.id);

test('比對用的摺疊：不分大小寫、全形英數與符號當半形、長度不變', () => {
  assert.strictEqual(S.fold('Ｓｈｉｆｔ＋空白'), 'shift+空白');
  assert.strictEqual(S.fold('Caps Lock'), 'caps lock');
  assert.strictEqual(S.fold('半　形'), '半 形');
  for (const text of ['Ｓｈｉｆｔ＋空白', 'İstanbul ǅ ß', '注音ㄓㄗ', '😀 emoji', '']) assert.strictEqual(S.fold(text).length, text.length, text);
  assert.strictEqual(S.fold(null), '');
});

test('查詢拆成詞：前後空白忽略、半形與全形空白都能分開、重複的只留一個', () => {
  assert.deepStrictEqual(S.terms('  空格  '), ['空格']);
  assert.deepStrictEqual(S.terms('Shift　空白 shift'), ['shift', '空白']);
  assert.deepStrictEqual(S.terms('   '), []);
  assert.deepStrictEqual(S.terms(''), []);
  assert.strictEqual(S.terms('a b c d e f g h i j k l').length, 8);
});

test('搜「空格」：關鍵字命中的列出「也可以找：」，照頁面順序', () => {
  const found = S.search(entries, '空格', PAGES);
  assert.deepStrictEqual(keys(found), ['candidate-space', 'shift-space']);
  assert.deepStrictEqual(found.counts, { candidates: 1, keyboard: 1 });
  const by = Object.fromEntries(found.results.map((r) => [r.entry.key, r]));
  assert.deepStrictEqual(by['candidate-space'].match, { options: [], hints: [], keywords: ['Space', '空格', '翻頁'] });
  assert.deepStrictEqual(by['shift-space'].match, { options: [], hints: [], keywords: ['Space', '空格'] });
});

test('搜選項名稱：多一行「選項：」，只列命中的選項', () => {
  const found = S.search(entries, '全半形', PAGES);
  assert.deepStrictEqual(keys(found), ['shift-space']);
  // 說明裡已經有，選項「切換全半形」也有。
  assert.deepStrictEqual(found.results[0].match.options.map((o) => o.name), ['切換全半形']);
  assert.deepStrictEqual(S.search(entries, '特大', PAGES).results[0].match.options.map((o) => o.name), ['特大']);
});

test('反灰停用的項目照樣找得到：帶停用原因，值照設定檔', () => {
  const entry = S.itemEntry(tap, 'mode', VALUE);
  assert.strictEqual(entry.disabled, true);
  assert.strictEqual(entry.reason, '不用 Shift 切換時不作用');
  assert.strictEqual(entry.value, '0.3 秒');
  // 停用的開關畫成關閉；設定檔裡的值不動。
  assert.strictEqual(S.itemEntry({ key: 'x', label: '測試', values: ['on', 'off'], value: 'on', disabled: true, disabled_reason: '停用' }, 'mode', VALUE).value, '關閉');
  // 沒停用就沒有原因。
  assert.strictEqual(S.itemEntry(toggle, 'mode', VALUE).reason, '');
});

test('目前的值照設定頁顯示的名稱：value_labels、畫面自己的對照表、開關是開啟／關閉', () => {
  assert.strictEqual(S.itemEntry(layout, 'candidates', VALUE).value, '直排');
  assert.strictEqual(S.itemEntry(selection, 'candidates', VALUE).value, '神經選字');
  assert.strictEqual(S.itemEntry(cursor, 'candidates', VALUE).value, '游標後方');
  assert.strictEqual(S.itemEntry(esc, 'candidates', VALUE).value, '開啟');
  assert.strictEqual(S.itemEntry(Object.assign({}, esc, { value: 'off' }), 'candidates', VALUE).value, '關閉');
  assert.strictEqual(S.itemEntry(Object.assign({}, size, { value: 'extra-large' }), 'candidates', VALUE).value, '特大');
});

test('選項名稱用畫面的對照表也搜得到（契約沒給 value_labels 的「選字方式」）', () => {
  const found = S.search(entries, '神經', PAGES);
  assert.deepStrictEqual(keys(found), ['selection']);
  assert.deepStrictEqual(found.results[0].match.options.map((o) => o.name), ['神經選字']);
});

test('選項提示也搜得到：名稱與說明沒有、提示裡有時多一行那個選項的提示', () => {
  const found = S.search(entries, '工作列', PAGES);
  assert.deepStrictEqual(keys(found), ['toggle-key']);
  const hit = found.results[0].match;
  assert.deepStrictEqual(hit.options, []);
  assert.deepStrictEqual(hit.hints.map((o) => [o.name, o.hint]), [['不用 Shift', '改按 Ctrl＋空白鍵，或點工作列的「中／英」切換。']]);
  assert.deepStrictEqual(hit.keywords, []);
  // 說明裡就有的詞，不必再列提示：「選字鍵」在候選字大小的說明裡、在選字排列的提示裡。
  const both = S.search(entries, '選字鍵', PAGES);
  assert.deepStrictEqual(keys(both), ['candidate-layout', 'candidate-size']);
  assert.deepStrictEqual(both.results[0].match.hints.map((o) => o.name), ['多排']);
  assert.deepStrictEqual(both.results[1].match, { options: [], hints: [], keywords: [] });
});

test('開關的「開啟」「關閉」不算選項名稱：只有說明真的寫了的才找得到', () => {
  assert.deepStrictEqual(S.itemEntry(esc, 'candidates', VALUE).options, []);
  const found = S.search(entries, '關閉', PAGES);
  assert.deepStrictEqual(keys(found), ['esc-clear']); // 說明「關閉時 Esc…」
  assert.deepStrictEqual(found.results[0].match, { options: [], hints: [], keywords: [] });
});

test('不分大小寫、全形英數當半形', () => {
  const want = ['toggle-key', 'shift-tap-ms', 'shift-space'];
  for (const query of ['shift', 'SHIFT', 'Ｓｈｉｆｔ', ' Shift ']) assert.deepStrictEqual(keys(S.search(entries, query, PAGES)), want, query);
  // 半形的 + 找得到全形的 ＋。
  assert.deepStrictEqual(keys(S.search(entries, 'ctrl+空白鍵', PAGES)), ['toggle-key']);
  assert.deepStrictEqual(keys(S.search(entries, 'shift+空白', PAGES)), ['shift-space']);
  assert.deepStrictEqual(keys(S.search(entries, 'font', PAGES)), ['candidate-size']);
});

test('多個詞用空白分開要全部命中，各自可以在不同欄位', () => {
  // 中英切換鍵：「Shift」在說明、「空白」在提示。
  assert.deepStrictEqual(keys(S.search(entries, 'Shift 空白', PAGES)), ['toggle-key', 'shift-space']);
  // 「熱鍵」在關鍵字、「shift」在名稱與說明。
  const found = S.search(entries, '熱鍵 shift', PAGES);
  assert.deepStrictEqual(keys(found), ['toggle-key']);
  assert.deepStrictEqual(found.results[0].match.keywords, ['中文', '快速鍵', '熱鍵']);
  assert.deepStrictEqual(keys(S.search(entries, 'Shift 字體', PAGES)), []);
  // 全形空白也能分開。
  assert.deepStrictEqual(keys(S.search(entries, 'Shift　全半形', PAGES)), ['shift-space']);
});

test('分組照側邊欄的頁面順序，組內照傳進來的順序；不依名稱命中重排', () => {
  const found = S.search(entries, 'shift', PAGES);
  assert.deepStrictEqual(found.groups.map((g) => g.page), ['mode', 'keyboard']);
  assert.deepStrictEqual(found.groups.map((g) => g.results.map((r) => r.entry.key)), [['toggle-key', 'shift-tap-ms'], ['shift-space']]);
  assert.deepStrictEqual(found.counts, { mode: 2, keyboard: 1 });
  // 名稱命中的（單按 Shift 的時限）不會排到只有說明命中的（中英切換鍵）前面。
  assert.ok(keys(found).indexOf('toggle-key') < keys(found).indexOf('shift-tap-ms'));
  // 不在 pages 裡的頁面排在最後，不會被丟掉。
  const extra = S.search(entries.concat([{ id: 'x', kind: 'item', page: 'future', key: 'x', label: 'Shift 新功能', description: '', options: [], keywords: [] }]), 'shift', PAGES);
  assert.deepStrictEqual(extra.groups.map((g) => g.page), ['mode', 'keyboard', 'future']);
});

test('非設定項的頁面本身是一筆結果：頁面名稱與關鍵字', () => {
  assert.deepStrictEqual(keys(S.search(entries, '更新', PAGES)), ['page:update']);
  const found = S.search(entries, '升級', PAGES);
  assert.deepStrictEqual(keys(found), ['page:update']);
  assert.deepStrictEqual(found.results[0].match.keywords, ['版本', '自動更新', '升級']);
});

test('設定頁本身當成結果時只比對頁名：頁首那一句（note）不比對', () => {
  const page = { id: 'page:keyboard', kind: 'page', page: 'keyboard', label: '鍵盤與符號', description: '', note: '提交時補標點，以及 Shift＋空白、Shift＋Delete 的作用。', keywords: [], options: [], value: '' };
  const withPage = [page].concat(entries);
  let found = S.search(withPage, '鍵盤與符號', PAGES);
  assert.deepStrictEqual(keys(found), ['page:keyboard']);
  assert.deepStrictEqual(found.counts, { keyboard: 1 });
  assert.deepStrictEqual(found.results[0].match, { options: [], hints: [], keywords: [] });
  // 搜頁名的一部分：那一頁本身排在該頁分組的最前面，筆數照實算。
  found = S.search(withPage, '符號', PAGES);
  assert.deepStrictEqual(found.groups.map((g) => [g.page, g.results.map((r) => r.entry.key || r.entry.id)]), [['keyboard', ['page:keyboard']]]);
  // 頁首那一句裡的字（補標點、Delete）不會讓這一頁多出一筆。
  assert.deepStrictEqual(keys(S.search(withPage, '補標點', PAGES)), []);
  assert.deepStrictEqual(keys(S.search(withPage, 'delete', PAGES)), []);
  // 「空格」的結果跟沒有這一筆時一樣。
  assert.deepStrictEqual(keys(S.search(withPage, '空格', PAGES)), keys(S.search(entries, '空格', PAGES)));
  // 多個詞要全部在頁名裡。
  assert.deepStrictEqual(keys(S.search(withPage, '鍵盤 符號', PAGES)), ['page:keyboard']);
  assert.deepStrictEqual(keys(S.search(withPage, '鍵盤 shift', PAGES)), []);
  // 頁面結果沒有停用這回事：預設選取可以是它。
  assert.strictEqual(S.firstEnabled(S.search(withPage, '鍵盤', PAGES).results), 0);
});

test('找不到、空的查詢：沒有結果', () => {
  for (const query of ['簡體', '', '   ']) {
    const found = S.search(entries, query, PAGES);
    assert.deepStrictEqual(found.results, []);
    assert.deepStrictEqual(found.groups, []);
    assert.deepStrictEqual(found.counts, {});
  }
});

test('沒有 keywords、value_hints 的項目：照樣能搜名稱、說明與選項', () => {
  const old = [toggle, tap, layout].map((item) => { const copy = Object.assign({}, item); delete copy.keywords; delete copy.value_hints; return S.itemEntry(copy, 'mode', VALUE); });
  assert.deepStrictEqual(keys(S.search(old, 'Shift', PAGES)), ['toggle-key', 'shift-tap-ms']);
  assert.deepStrictEqual(keys(S.search(old, '多排', PAGES)), ['candidate-layout']);
  assert.deepStrictEqual(keys(S.search(old, '熱鍵', PAGES)), []); // 只寫在關鍵字裡
  assert.deepStrictEqual(keys(S.search(old, '工作列', PAGES)), []); // 只寫在提示裡
  // 欄位型別不對（不是陣列、不是字串）當作沒有，不出錯。
  const odd = S.itemEntry({ key: 'x', label: '測試', values: ['on', 'off'], value: 'on', keywords: 'abc', value_hints: 'no' }, 'mode', VALUE);
  assert.deepStrictEqual(odd.keywords, []);
  assert.deepStrictEqual(S.itemEntry({ key: 'x', label: '測試', values: ['on', 'off'], value: 'on', keywords: ['好', 3, ''] }, 'mode', VALUE).keywords, ['好']);
});

test('標示命中的字：切成段，原文不變（全形、大小寫照原樣）', () => {
  assert.deepStrictEqual(S.pieces('切換全半形時也包含英文與數字。', ['半形']),
    [{ text: '切換全', hit: false }, { text: '半形', hit: true }, { text: '時也包含英文與數字。', hit: false }]);
  assert.deepStrictEqual(S.pieces('Shift＋空白', ['shift']), [{ text: 'Shift', hit: true }, { text: '＋空白', hit: false }]);
  assert.deepStrictEqual(S.pieces('Ｓｈｉｆｔ鍵', ['shift']), [{ text: 'Ｓｈｉｆｔ', hit: true }, { text: '鍵', hit: false }]);
  // 多個詞、重疊與相鄰的合併，每段都接得回原文。
  assert.deepStrictEqual(S.ranges('候選候選窗', ['候選', '選候']), [[0, 4]]);
  assert.deepStrictEqual(S.ranges('候選窗的空白鍵', ['候選', '空白']), [[0, 2], [4, 6]]);
  for (const [text, words] of [['單按 Shift 的時限', ['shift', '時限']], ['沒有命中', ['xyz']], ['', ['a']]]) {
    assert.strictEqual(S.pieces(text, words).map((p) => p.text).join(''), text);
  }
  assert.deepStrictEqual(S.pieces('沒有命中', ['xyz']), [{ text: '沒有命中', hit: false }]);
});

test('候選字大小（#396）：搜「字體」「放大」「大小」都找得到', () => {
  let hit = S.search(entries, '字體', PAGES).results.find((r) => r.entry.key === 'candidate-size');
  assert.deepStrictEqual(hit.match.keywords, ['字體', '字型', '字級', '看不清楚', '老花眼', 'Font']);
  hit = S.search(entries, '放大', PAGES).results.find((r) => r.entry.key === 'candidate-size');
  assert.deepStrictEqual(hit.match, { options: [], hints: [], keywords: [] });
  assert.deepStrictEqual(keys(S.search(entries, '大小', PAGES)), ['candidate-size']);
});

test('預設選取第一筆沒有停用的結果；全部停用時才選第一筆', () => {
  // 「時」：第一筆是反灰的單按 Shift 的時限，預設選第二筆；順序不變，反灰的還在第一筆。
  const found = S.search(entries, '時', PAGES);
  assert.strictEqual(found.results[0].entry.key, 'shift-tap-ms');
  assert.strictEqual(found.results[0].entry.disabled, true);
  assert.strictEqual(S.firstEnabled(found.results), 1);
  // 第一筆本來就能改：選它。
  assert.strictEqual(S.firstEnabled(S.search(entries, 'shift', PAGES).results), 0);
  // 只找到反灰的項目：選第一筆。
  const only = S.search(entries, '延遲', PAGES);
  assert.deepStrictEqual(keys(only), ['shift-tap-ms']);
  assert.strictEqual(S.firstEnabled(only.results), 0);
  const off = (key) => ({ entry: { key, disabled: true } });
  const on = (key) => ({ entry: { key, disabled: false } });
  assert.strictEqual(S.firstEnabled([off('a'), off('b'), off('c')]), 0);
  assert.strictEqual(S.firstEnabled([off('a'), off('b'), on('c'), on('d')]), 2);
  // 頁面本身的結果沒有 disabled 欄位，當作能前往。
  assert.strictEqual(S.firstEnabled([off('a'), { entry: { id: 'page:update', kind: 'page' } }]), 1);
  // 沒有結果。
  assert.strictEqual(S.firstEnabled([]), -1);
  assert.strictEqual(S.firstEnabled(S.search(entries, '簡體', PAGES).results), -1);
});

test('↑↓ 移動選取：到頭就停', () => {
  assert.strictEqual(S.step(0, 1, 4), 1);
  assert.strictEqual(S.step(3, 1, 4), 3);
  assert.strictEqual(S.step(0, -1, 4), 0);
  assert.strictEqual(S.step(2, -1, 4), 1);
  assert.strictEqual(S.step(-1, 1, 4), 1);
  assert.strictEqual(S.step(0, 1, 0), -1);
  // 從預設選取的第二筆（第一筆是反灰的）按 ↑ 照樣走得到第一筆。
  assert.strictEqual(S.step(S.firstEnabled(S.search(entries, '時', PAGES).results), -1, 4), 0);
});

test('index.html 在 app.js 之前載入 search.js，搜尋框在導覽之前', () => {
  const html = fs.readFileSync(path.join(__dirname, '../ui/index.html'), 'utf8');
  assert.ok(html.indexOf('<script src="search.js">') > 0 && html.indexOf('<script src="search.js">') < html.indexOf('<script src="app.js">'));
  // Tab 順序照文件順序：搜尋框排在第一個導覽按鈕之前；清除鈕不占 Tab 站。
  assert.ok(html.indexOf('id="search-input"') > 0 && html.indexOf('id="search-input"') < html.indexOf('class="nav"'));
  assert.match(html, /<input id="search-input"[^>]+type="search"[^>]+placeholder="搜尋設定"/);
  assert.match(html, /<label class="sr-only" for="search-input">搜尋設定<\/label>/);
  assert.match(html, /<button type="button" id="search-clear"[^>]+tabindex="-1"[^>]+aria-label="清除搜尋"[^>]+hidden>/);
});
