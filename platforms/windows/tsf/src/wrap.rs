//! - TSF 文件：在反白頭尾各插一個括號，不重寫反白裡的字，重寫會丟掉 Word 的格式
//! - IMM32 程式經系統相容層：context 的文件只有組字，讀不到反白，系統 EDIT 改用 EM_GETSEL、EM_REPLACESEL
use std::cell::{Cell, RefCell};

use windows::Win32::Foundation::{HWND, LPARAM, WPARAM};
use windows::Win32::UI::Controls::{EM_GETPASSWORDCHAR, EM_GETSEL, EM_REPLACESEL};
use windows::Win32::UI::TextServices::{
    ITfContext, ITfEditSession, ITfEditSession_Impl, ITfRange, TF_ANCHOR_END, TF_ANCHOR_START, TF_DEFAULT_SELECTION,
    TF_ES_READ, TF_ES_READWRITE, TF_ES_SYNC, TF_SELECTION,
};
use windows::Win32::UI::WindowsAndMessaging::{
    GetWindowLongW, IsWindowUnicode, SendMessageW, ES_PASSWORD, ES_READONLY, GWL_STYLE, WM_GETTEXT,
};
use windows_core::{implement, ComObject};

use crate::log::zdebug;

pub fn opening_key(key: &str) -> bool {
    matches!(key.strip_prefix("Ctrl+").unwrap_or(key), "(" | "[" | "{" | "<")
}

type Pair = Option<(String, String)>;

/// `pair` 只在確定有反白時才呼叫
pub fn tsf(ctx: &ITfContext, client: u32, pair: impl FnOnce() -> Pair) -> bool {
    crate::object_created();
    let session = ComObject::new(Wrap {
        ctx: ctx.clone(),
        range: RefCell::new(None),
        pair: RefCell::new(None),
        reason: Cell::new("not_run"),
    });
    let edit: ITfEditSession = session.to_interface();
    let run = |flags| unsafe { ctx.RequestEditSession(client, &edit, TF_ES_SYNC | flags) }.is_ok();
    if !run(TF_ES_READ) {
        session.reason.set("edit_session_refused");
    } else if session.range.borrow().is_some() {
        match pair() {
            None => session.reason.set("engine_declined"),
            Some((open, close)) => {
                *session.pair.borrow_mut() = Some((open.encode_utf16().collect(), close.encode_utf16().collect()));
                if !run(TF_ES_READWRITE) {
                    session.reason.set("edit_session_refused");
                }
            }
        }
    }
    zdebug!("wrap selection={}", session.reason.get()); // 只記原因代碼，不記文字
    session.reason.get() == "wrapped"
}

/// 同一個物件跑兩次：讀取時記下反白（`range`），引擎給了括號（`pair`）之後再寫入
#[implement(ITfEditSession)]
struct Wrap {
    ctx: ITfContext,
    range: RefCell<Option<ITfRange>>,
    pair: RefCell<Option<(Vec<u16>, Vec<u16>)>>,
    reason: Cell<&'static str>,
}
impl Drop for Wrap {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}
impl ITfEditSession_Impl for Wrap_Impl {
    fn DoEditSession(&self, ec: u32) -> windows_core::Result<()> {
        crate::guarded("WrapSelection", || unsafe {
            match self.pair.borrow().as_ref() {
                None => self.find(ec),
                Some((open, close)) => self.wrap(ec, open, close),
            }
        })
    }
}
impl Wrap {
    unsafe fn find(&self, ec: u32) -> windows_core::Result<()> {
        let mut selected = [TF_SELECTION::default()];
        let mut fetched = 0;
        self.ctx.GetSelection(ec, TF_DEFAULT_SELECTION, &mut selected, &mut fetched)?;
        let Some(range) = std::mem::ManuallyDrop::take(&mut selected[0].range) else {
            self.reason.set("no_selection");
            return Ok(());
        };
        if fetched != 1 || range.IsEmpty(ec)?.as_bool() {
            self.reason.set("caret");
            return Ok(());
        }
        *self.range.borrow_mut() = Some(range);
        Ok(())
    }

    unsafe fn wrap(&self, ec: u32, open: &[u16], close: &[u16]) -> windows_core::Result<()> {
        let Some(range) = self.range.borrow().clone() else {
            return Ok(());
        };
        let end = range.Clone()?;
        end.Collapse(ec, TF_ANCHOR_END)?;
        self.reason.set("close_refused");
        end.SetText(ec, 0, close)?;
        let start = range.Clone()?;
        start.Collapse(ec, TF_ANCHOR_START)?;
        if let Err(e) = start.SetText(ec, 0, open) {
            // SetText 之後 end 涵蓋剛插的閉括號
            let _ = end.SetText(ec, 0, &[]);
            self.reason.set("open_refused");
            return Err(e);
        }
        self.reason.set("wrapped");
        end.Collapse(ec, TF_ANCHOR_END)?;
        crate::edit::select(&self.ctx, ec, &end)
    }
}

const EDIT_LIMIT: usize = 1 << 20;

/// EM_REPLACESEL 帶 TRUE 才能 Ctrl+Z 復原；`pair` 只在確定有反白時才呼叫
pub fn edit_control(hwnd: HWND, pair: impl FnOnce() -> Pair) -> bool {
    let reason = unsafe { edit_wrap(hwnd, pair) };
    zdebug!("wrap selection={}", reason);
    reason == "edit_wrapped"
}

unsafe fn edit_wrap(hwnd: HWND, pair: impl FnOnce() -> Pair) -> &'static str {
    // ANSI 視窗的 EM_GETSEL 是位元組位置，對不上 WM_GETTEXT 的 UTF-16
    if !IsWindowUnicode(hwnd).as_bool() {
        return "edit_ansi";
    }
    let send = |msg: u32, w: usize, l: isize| SendMessageW(hwnd, msg, Some(WPARAM(w)), Some(LPARAM(l))).0;
    // 程式送的 EM_REPLACESEL 連唯讀的 EDIT 也照改
    if GetWindowLongW(hwnd, GWL_STYLE) & (ES_PASSWORD | ES_READONLY) != 0 || send(EM_GETPASSWORDCHAR, 0, 0) != 0 {
        return "edit_protected";
    }
    let (mut start, mut end) = (0u32, 0u32);
    send(EM_GETSEL, &mut start as *mut u32 as usize, &mut end as *mut u32 as isize);
    if start >= end {
        return "edit_caret";
    }
    if end as usize > EDIT_LIMIT {
        return "edit_length";
    }
    let Some((open, close)) = pair() else {
        return "engine_declined";
    };
    let mut text = vec![0u16; end as usize + 1];
    let copied = send(WM_GETTEXT, text.len(), text.as_mut_ptr() as isize);
    if copied < end as isize {
        return "edit_short_text";
    }
    let mut replaced: Vec<u16> = open.encode_utf16().collect();
    replaced.extend_from_slice(&text[start as usize..end as usize]);
    replaced.extend(close.encode_utf16());
    replaced.push(0);
    send(EM_REPLACESEL, 1, replaced.as_ptr() as isize);
    "edit_wrapped"
}
