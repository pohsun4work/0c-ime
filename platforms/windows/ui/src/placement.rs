//! 螢幕座標可為負數；候選窗在縮放後也必須留在工作區。
use windows::Win32::Foundation::RECT;

/// 放在游標上方（above）或下方時視窗的頂端。
fn side_top(y: i32, caret_height: i32, gap: i32, height: i32, above: bool) -> i32 {
    if above {
        y.saturating_sub(gap).saturating_sub(height)
    } else {
        y.saturating_add(caret_height).saturating_add(gap)
    }
}

/// 游標上方（above）或下方放不放得下 height 高的視窗。
pub fn fits(y: i32, caret_height: i32, gap: i32, height: i32, above: bool, work: RECT) -> bool {
    let top = side_top(y, caret_height, gap, height, above);
    if above {
        top >= work.top
    } else {
        top.saturating_add(height) <= work.bottom
    }
}

/// 要不要放游標上方：下方放得下放下方，否則放上方；上下都放不下（特大字級的直排、游標在螢幕中間，#396）時
/// 放在空間較大的一邊，再由 place 推回工作區，蓋住游標附近的部分最少。
pub fn prefers_above(y: i32, caret_height: i32, gap: i32, height: i32, work: RECT) -> bool {
    if fits(y, caret_height, gap, height, false, work) {
        return false;
    }
    if fits(y, caret_height, gap, height, true, work) {
        return true;
    }
    let room_below = work.bottom.saturating_sub(side_top(y, caret_height, gap, 0, false));
    let room_above = side_top(y, caret_height, gap, 0, true).saturating_sub(work.top);
    room_above > room_below
}

/// above：放游標上方，否則放下方；放不下的部分夾回工作區。
pub fn place(x: i32, y: i32, caret_height: i32, gap: i32, width: i32, height: i32, above: bool, work: RECT) -> RECT {
    let width = width
        .max(1)
        .min(work.right.saturating_sub(work.left).max(1));
    let height = height
        .max(1)
        .min(work.bottom.saturating_sub(work.top).max(1));
    let left = x.clamp(work.left, work.right.saturating_sub(width).max(work.left));
    let top = side_top(y, caret_height, gap, height, above).clamp(work.top, work.bottom.saturating_sub(height).max(work.top));
    RECT {
        left,
        top,
        right: left.saturating_add(width),
        bottom: top.saturating_add(height),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tall_windows_take_the_roomier_side_of_the_caret() {
        let work = RECT { left: 0, top: 0, right: 1920, bottom: 1040 };
        let auto = |y: i32, height: i32| place(100, y, 20, 2, 300, height, prefers_above(y, 20, 2, height, work), work);
        // 放得下：下方；下方放不下而上方放得下：上方（跟以前一樣）。
        assert_eq!(auto(300, 200).top, 322);
        assert_eq!(auto(900, 200).top, 698);
        // #396：上下都放不下。游標在上半部（下方空間大）：放下方再推回工作區，蓋住的部分最少。
        let r = auto(300, 800);
        assert_eq!((r.top, r.bottom), (240, 1040));
        // 游標在下半部（上方空間大）：放上方再推回工作區。
        let r = auto(700, 800);
        assert_eq!((r.top, r.bottom), (0, 800));
    }
    #[test]
    fn scaled_windows_fit_negative_monitors_and_extreme_carets() {
        for work in [
            RECT {
                left: 0,
                top: 0,
                right: 1920,
                bottom: 1040,
            },
            RECT {
                left: -1920,
                top: -200,
                right: 0,
                bottom: 840,
            },
        ] {
            for (x, y) in [
                (work.left, work.top),
                (work.right - 1, work.bottom - 1),
                (i32::MIN, i32::MIN),
                (i32::MAX, i32::MAX),
            ] {
                for dpi in [96, 120, 144, 192, 288, 384] {
                    for above in [false, true] {
                        let r = place(x, y, 20 * dpi / 96, dpi as i32 / 96, 400 * dpi / 96, 600 * dpi / 96, above, work);
                        assert!(
                            r.left >= work.left
                                && r.top >= work.top
                                && r.right <= work.right
                                && r.bottom <= work.bottom
                        );
                        assert!(r.right > r.left && r.bottom > r.top);
                    }
                }
            }
        }
    }

    #[test]
    fn caller_picks_the_side() {
        let work = RECT {
            left: 0,
            top: 0,
            right: 1920,
            bottom: 1040,
        };
        assert!(fits(900, 20, 2, 60, false, work));
        assert!(!fits(900, 20, 2, 320, false, work));
        assert!(fits(900, 20, 2, 320, true, work));
        assert!(!fits(100, 20, 2, 320, true, work));
        assert_eq!(place(100, 900, 20, 2, 200, 60, true, work).bottom, 898);
        assert_eq!(place(100, 900, 20, 2, 200, 60, false, work).top, 922);
    }
}
