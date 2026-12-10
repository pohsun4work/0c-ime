//! 卡住紀錄：每個鍵的計時留在記憶體，卡住時才寫進 tsf.log。
//! 不寫鍵碼與文字：虛擬鍵碼只留在記憶體，用來把同一鍵的 TestKeyDown 與 KeyDown 併成一筆。
use std::cell::RefCell;
use std::collections::VecDeque;
use std::sync::Mutex;
use std::time::Instant;

const THRESHOLD_MS: f64 = 80.0;
const KEEP: usize = 64;
const BEFORE_MS: u64 = 10_000;
const AFTER_KEYS: usize = 3;
const AFTER_MS: u64 = 2_000;
const MERGE_MS: u64 = 2_000;
const LISTED_CALLS: usize = 6;

#[derive(Clone, Default)]
pub struct Call {
    pub label: String,
    pub connect: f64,
    pub write: f64,
    pub wait: f64,
    pub read: f64,
    pub engine: Option<f64>,
    pub failed: Option<&'static str>,
}

impl Call {
    fn total(&self) -> f64 {
        self.connect + self.write + self.wait + self.read
    }
}

#[derive(Clone, Default)]
struct Key {
    at_ms: u64,
    vk: u32,
    composing: usize,
    host_gap_ms: Option<u32>,
    phases: Vec<(&'static str, f64)>,
    calls: Vec<Call>,
    attempts: u32,
    replayed: usize,
    gave_up: bool,
    written: bool,
}

impl Key {
    fn total(&self) -> f64 {
        self.phases.iter().map(|(_, ms)| ms).sum()
    }

    fn slow(&self) -> bool {
        self.total() >= THRESHOLD_MS
            || self.host_gap_ms.is_some_and(|g| g as f64 >= THRESHOLD_MS)
            || self.gave_up
            || self.calls.iter().any(|c| c.failed.is_some() || c.total() >= THRESHOLD_MS)
    }
}

struct Trigger {
    at_ms: u64,
    keys_left: usize,
}

#[derive(Default)]
struct Tracker {
    ring: VecDeque<Key>,
    trigger: Option<Trigger>,
}

static TRACKER: Mutex<Tracker> = Mutex::new(Tracker {
    ring: VecDeque::new(),
    trigger: None,
});

thread_local! {
    static ACTIVE: RefCell<Option<(Key, Instant)>> = const { RefCell::new(None) };
}

fn tracker() -> std::sync::MutexGuard<'static, Tracker> {
    TRACKER.lock().unwrap_or_else(|e| e.into_inner())
}

fn with_active(f: impl FnOnce(&mut Key)) {
    ACTIVE.with_borrow_mut(|a| {
        if let Some((key, _)) = a.as_mut() {
            f(key);
        }
    });
}

fn now_ms() -> u64 {
    crate::log::epoch_ms() as u64
}

pub fn elapsed_ms(start: Instant) -> f64 {
    start.elapsed().as_secs_f64() * 1000.0
}

fn class(vk: u32) -> &'static str {
    match vk {
        0x41..=0x5A => "字母",
        0x30..=0x39 | 0x60..=0x69 => "數字",
        0x20 => "空白",
        0x6A..=0x6F | 0xBA..=0xC0 | 0xDB..=0xDF | 0xE2 => "標點",
        _ => "其他",
    }
}

/// 按鍵訊息產生到現在過了多久。GetMessageTime 是這個執行緒最後取出的訊息時間（32 位元毫秒、會繞回），
/// 有些程式不是從訊息迴圈把按鍵交給 TSF，拿到的是更早的訊息：比上一鍵開始還早就不是這一鍵的。
fn host_gap_ms(since_previous_ms: Option<u64>) -> Option<u32> {
    use windows::Win32::System::SystemInformation::GetTickCount;
    use windows::Win32::UI::WindowsAndMessaging::GetMessageTime;
    let gap = unsafe { GetTickCount().wrapping_sub(GetMessageTime() as u32) };
    (u64::from(gap) < since_previous_ms.unwrap_or(60_000)).then_some(gap)
}

pub struct KeyScope {
    phase: Option<&'static str>,
}

pub fn begin(phase: &'static str, vk: u32, composing: impl FnOnce() -> usize) -> KeyScope {
    if ACTIVE.with_borrow(Option::is_some) {
        return KeyScope { phase: None };
    }
    let key = {
        let mut t = tracker();
        let now = now_ms();
        let merge = phase == "按下"
            && t.ring.back().is_some_and(|k| {
                k.vk == vk && k.phases.len() == 1 && k.phases[0].0 == "測試" && now.saturating_sub(k.at_ms) < MERGE_MS
            });
        if merge {
            let mut key = t.ring.pop_back().unwrap_or_default();
            key.written = false;
            key
        } else {
            let since_previous = t.ring.back().map(|k| now.saturating_sub(k.at_ms));
            Key {
                at_ms: now,
                vk,
                composing: composing(),
                host_gap_ms: host_gap_ms(since_previous),
                ..Default::default()
            }
        }
    };
    ACTIVE.set(Some((key, Instant::now())));
    KeyScope { phase: Some(phase) }
}

impl Drop for KeyScope {
    fn drop(&mut self) {
        let Some(phase) = self.phase else { return };
        let Some((mut key, started)) = ACTIVE.take() else { return };
        let merged = !key.phases.is_empty();
        key.phases.push((phase, elapsed_ms(started)));
        let lines = tracker().finish(key, !merged);
        crate::log::lines(&lines);
    }
}

pub fn call(c: Call) {
    let unclaimed = ACTIVE.with_borrow_mut(|a| match a {
        Some((key, _)) => {
            key.calls.push(c);
            None
        }
        None => Some(c),
    });
    let Some(c) = unclaimed else { return };
    let key = Key {
        at_ms: now_ms(),
        calls: vec![c],
        ..Default::default()
    };
    let lines = tracker().finish(key, true);
    crate::log::lines(&lines);
}

pub fn note_attempts(n: u32) {
    with_active(|key| key.attempts = key.attempts.max(n));
}

pub fn note_replayed(n: usize) {
    with_active(|key| key.replayed += n);
}

pub fn note_gave_up() {
    with_active(|key| key.gave_up = true);
}

pub fn flush() {
    let lines = tracker().flush();
    crate::log::lines(&lines);
}

impl Tracker {
    fn finish(&mut self, key: Key, new_key: bool) -> Vec<String> {
        let slow = key.slow();
        let at = key.at_ms;
        let counts = new_key && !key.phases.is_empty();
        self.ring.push_back(key);
        while self.ring.len() > KEEP {
            self.ring.pop_front();
        }
        match self.trigger.as_mut() {
            Some(tr) => {
                if counts {
                    tr.keys_left = tr.keys_left.saturating_sub(1);
                }
                if tr.keys_left == 0 || at.saturating_sub(tr.at_ms) > AFTER_MS {
                    return self.flush();
                }
            }
            None if slow => {
                self.trigger = Some(Trigger { at_ms: at, keys_left: AFTER_KEYS });
            }
            None => {}
        }
        Vec::new()
    }

    fn flush(&mut self) -> Vec<String> {
        let Some(tr) = self.trigger.take() else { return Vec::new() };
        let from = tr.at_ms.saturating_sub(BEFORE_MS);
        let mut out = vec![format!("計時：卡住紀錄，有鍵超過 {} ms 或失敗（＊）", THRESHOLD_MS)];
        for k in self.ring.iter_mut() {
            if !k.written && k.at_ms >= from {
                out.push(describe(k));
            }
            k.written = true;
        }
        out
    }
}

fn describe(k: &Key) -> String {
    let star = if k.slow() { "＊" } else { "" };
    let mut s = if k.phases.is_empty() {
        format!("計時：{}非按鍵 t={}", star, k.at_ms)
    } else {
        format!("計時：{}鍵 t={} {}", star, k.at_ms, class(k.vk))
    };
    if !k.phases.is_empty() {
        s += &format!(" 組字 {} 字", k.composing);
        if let Some(gap) = k.host_gap_ms {
            s += &format!(" 程式延遲 {} ms", gap);
        }
        for (phase, ms) in &k.phases {
            s += &format!(" {} {:.1}", phase, ms);
        }
        s += &format!(" 共 {:.1} ms", k.total());
    }
    if k.attempts > 1 {
        s += &format!(" 試 {} 次", k.attempts);
    }
    if k.replayed > 0 {
        s += &format!(" 重送 {} 筆", k.replayed);
    }
    if k.gave_up {
        s += " 放棄";
    }
    let mut calls: Vec<&Call> = k.calls.iter().collect();
    let others = calls.len().saturating_sub(LISTED_CALLS);
    let mut hidden = 0.0;
    if others > 0 {
        calls.sort_by(|a, b| b.total().total_cmp(&a.total()));
        hidden = calls[LISTED_CALLS..].iter().map(|c| c.total()).sum();
        calls.truncate(LISTED_CALLS);
    }
    for (i, c) in calls.iter().enumerate() {
        s += if i == 0 { "｜" } else { "；" };
        s += &c.label;
        if c.connect >= 0.1 {
            s += &format!(" 連線 {:.1}", c.connect);
        }
        s += &format!(" 寫 {:.1} 等 {:.1} 讀 {:.1}", c.write, c.wait, c.read);
        if let Some(e) = c.engine {
            s += &format!("（引擎 {:.1}）", e);
        }
        if let Some(f) = c.failed {
            s += &format!(" {}失敗", f);
        }
    }
    if others > 0 {
        s += &format!("；其他 {} 次共 {:.1}", others, hidden);
    }
    s
}

#[cfg(test)]
mod tests {
    use super::*;

    fn key(at_ms: u64, total: f64) -> Key {
        Key { at_ms, vk: 0x41, composing: 2, phases: vec![("按下", total)], ..Default::default() }
    }

    #[test]
    fn classes_follow_the_physical_key() {
        assert_eq!(class(0x41), "字母");
        assert_eq!(class(0x33), "數字");
        assert_eq!(class(0x63), "數字");
        assert_eq!(class(0x20), "空白");
        assert_eq!(class(0xBC), "標點");
        assert_eq!(class(0x0D), "其他");
    }

    #[test]
    fn a_slow_key_is_written_after_the_next_keys_with_the_keys_before() {
        let mut t = Tracker::default();
        assert!(t.finish(key(1_000, 5.0), true).is_empty());
        assert!(t.finish(key(20_000, 5.0), true).is_empty());
        assert!(t.finish(key(25_000, 120.0), true).is_empty());
        assert!(t.finish(key(25_100, 5.0), true).is_empty());
        assert!(t.finish(key(25_200, 5.0), true).is_empty());
        let lines = t.finish(key(25_300, 5.0), true);
        assert_eq!(lines.len(), 1 + 5, "{lines:?}");
        assert!(lines[1].contains("t=20000"), "卡住前 10 秒內的鍵：{lines:?}");
        assert!(lines[2].starts_with("計時：＊鍵 t=25000 字母 組字 2 字"), "{lines:?}");
        assert!(lines.iter().all(|l| !l.contains("vk=") && !l.contains("exe=")));
        assert!(t.finish(key(25_400, 200.0), true).is_empty());
        let again = t.finish(key(30_000, 5.0), true);
        assert!(again.iter().all(|l| !l.contains("t=25000")), "寫過的不重寫：{again:?}");
    }

    #[test]
    fn a_key_that_stalls_in_key_down_after_its_test_was_written_is_written_again() {
        let mut t = Tracker::default();
        t.finish(key(1_000, 120.0), true);
        t.finish(key(1_100, 5.0), true);
        t.finish(key(1_200, 5.0), true);
        let mut tested = key(1_300, 2.0);
        tested.phases = vec![("測試", 2.0)];
        assert!(!t.finish(tested, true).is_empty(), "第三個鍵的 TestKeyDown 寫出上一次");
        let mut merged = t.ring.pop_back().unwrap();
        merged.written = false;
        merged.phases.push(("按下", 600.0));
        assert!(t.finish(merged, false).is_empty());
        t.finish(key(2_000, 5.0), true);
        t.finish(key(2_100, 5.0), true);
        let lines = t.finish(key(2_200, 5.0), true);
        assert!(lines.iter().any(|l| l.contains("t=1300") && l.contains("測試 2.0 按下 600.0")), "{lines:?}");
    }

    #[test]
    fn failed_calls_trigger_and_many_calls_are_summarised() {
        let mut k = key(1_000, 5.0);
        for _ in 0..10 {
            k.calls.push(Call { label: "handle key".into(), wait: 1.0, ..Default::default() });
        }
        k.calls.push(Call { label: "handle key".into(), wait: 1000.0, failed: Some("等回應"), ..Default::default() });
        assert!(k.slow());
        let line = describe(&k);
        assert!(line.contains("等 1000.0 讀 0.0 等回應失敗"), "{line}");
        assert!(line.contains("其他 5 次共 5.0"), "{line}");
    }
}
