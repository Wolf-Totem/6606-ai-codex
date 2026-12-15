import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowLeft, ArrowRight, CheckCircle2, Sparkles, X } from "lucide-react";

export interface TourStep {
  id: string;
  tab: "home" | "guide" | "keys" | "media" | "settings";
  title: string;
  description: string;
  tip?: string;
  completed?: boolean;
}

interface TourOverlayProps {
  active: boolean;
  steps: TourStep[];
  stepIndex: number;
  onStepChange: (index: number) => void;
  onSwitchTab: (tab: TourStep["tab"]) => void;
  onClose: () => void;
  onNeverShow: () => void;
  onFinish: () => void;
}

interface RectBox {
  top: number;
  left: number;
  width: number;
  height: number;
}

function clamp(v: number, min: number, max: number): number {
  if (max < min) return min;
  return Math.min(Math.max(v, min), max);
}

export default function TourOverlay({
  active,
  steps,
  stepIndex,
  onStepChange,
  onSwitchTab,
  onClose,
  onNeverShow,
  onFinish,
}: TourOverlayProps) {
  const [rect, setRect] = useState<RectBox | null>(null);
  const [popHeight, setPopHeight] = useState<number>(210);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const step = steps[stepIndex];

  useEffect(() => {
    if (!active || !step) return;
    onSwitchTab(step.tab);
  }, [active, stepIndex]);

  useLayoutEffect(() => {
    if (!active || !step) {
      setRect(null);
      return;
    }

    let cancelled = false;

    const measurePopover = () => {
      if (cancelled || !popoverRef.current) return;
      const pr = popoverRef.current.getBoundingClientRect();
      if (pr.height > 0) {
        setPopHeight((prev) => (Math.abs(prev - pr.height) > 2 ? Math.ceil(pr.height) : prev));
      }
    };

    const measureTarget = (doScroll: boolean) => {
      if (cancelled) return;
      const el = document.querySelector(`[data-tour="${step.id}"]`) as HTMLElement | null;
      if (!el) {
        setRect(null);
        measurePopover();
        return;
      }
      if (doScroll) {
        // 如果目标卡片比较高，优先把它滚到靠上位置，给下方或上方留出充足空间且整个操作区可见
        const raw = el.getBoundingClientRect();
        const blockMode: ScrollLogicalPosition = raw.height > window.innerHeight * 0.45 ? "start" : "center";
        el.scrollIntoView({ behavior: "auto", block: blockMode, inline: "nearest" });
      }
      const r = el.getBoundingClientRect();
      const pad = 6;
      const top = clamp(r.top - pad, 6, window.innerHeight - 16);
      const left = clamp(r.left - pad, 6, window.innerWidth - 16);
      const bottom = clamp(r.bottom + pad, top + 24, window.innerHeight - 6);
      const right = clamp(r.right + pad, left + 24, window.innerWidth - 6);
      setRect({
        top,
        left,
        width: Math.max(24, right - left),
        height: Math.max(24, bottom - top),
      });
      measurePopover();
    };

    const onViewportChange = () => measureTarget(false);

    const raf = window.requestAnimationFrame(() => measureTarget(true));
    const t1 = window.setTimeout(() => measureTarget(true), 90);
    const t2 = window.setTimeout(() => measureTarget(false), 240);
    window.addEventListener("resize", onViewportChange);
    window.addEventListener("scroll", onViewportChange, true);

    return () => {
      cancelled = true;
      window.cancelAnimationFrame(raf);
      window.clearTimeout(t1);
      window.clearTimeout(t2);
      window.removeEventListener("resize", onViewportChange);
      window.removeEventListener("scroll", onViewportChange, true);
    };
  }, [active, stepIndex, step?.id, step?.tab, step?.completed]);

  if (!active || !step) return null;

  const isFirst = stepIndex === 0;
  const isLast = stepIndex === steps.length - 1;

  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const gap = 14;
  const edgePad = 14;

  // 当高亮卡片很高、上下可用空间不足一张常规竖向卡片时，自动切为宽条底部/顶部悬浮指引栏：
  // 绝不压扁、绝不出滚动条、按钮永远 100% 完整可见，且不挡住高亮操作区！
  let compactDock = false;
  let popWidth = Math.min(410, vw - edgePad * 2);
  let popTop = clamp(vh / 2 - popHeight / 2, edgePad, vh - popHeight - edgePad);
  let popLeft = clamp(vw / 2 - popWidth / 2, edgePad, vw - popWidth - edgePad);

  if (rect) {
    const spaceBelow = vh - (rect.top + rect.height) - edgePad;
    const spaceAbove = rect.top - edgePad;
    const alignedLeft = clamp(rect.left, edgePad, vw - popWidth - edgePad);
    const comfortableCardH = Math.max(popHeight, 215);

    if (spaceBelow >= comfortableCardH + gap) {
      popTop = rect.top + rect.height + gap;
      popLeft = alignedLeft;
    } else if (spaceAbove >= comfortableCardH + gap) {
      popTop = rect.top - popHeight - gap;
      popLeft = alignedLeft;
    } else {
      // 切换为宽屏横条悬浮引导栏（高约 115px），放在最宽敞的一侧（下优先，其次上）
      compactDock = true;
      popWidth = Math.min(820, vw - edgePad * 2);
      popLeft = clamp(vw / 2 - popWidth / 2, edgePad, vw - popWidth - edgePad);
      const estBarH = Math.min(popHeight, 145);
      if (spaceBelow >= spaceAbove) {
        popTop = clamp(vh - estBarH - edgePad, edgePad, vh - 96 - edgePad);
      } else {
        popTop = edgePad;
      }
    }
  }

  return (
    <div className="tour-root" role="dialog" aria-modal="false">
      {!rect ? (
        <div className="tour-backdrop-full" />
      ) : (
        <>
          {/* 四边镂空遮罩：高亮框内部 100% 可点击、输入、选分组与保存，边走指引边配完 */}
          <div className="tour-mask-strip" style={{ top: 0, left: 0, width: "100vw", height: Math.max(0, rect.top) }} />
          <div
            className="tour-mask-strip"
            style={{
              top: rect.top + rect.height,
              left: 0,
              width: "100vw",
              height: Math.max(0, vh - (rect.top + rect.height)),
            }}
          />
          <div
            className="tour-mask-strip"
            style={{ top: rect.top, left: 0, width: Math.max(0, rect.left), height: rect.height }}
          />
          <div
            className="tour-mask-strip"
            style={{
              top: rect.top,
              left: rect.left + rect.width,
              width: Math.max(0, vw - (rect.left + rect.width)),
              height: rect.height,
            }}
          />
          <div
            className="tour-spotlight"
            style={{
              top: rect.top,
              left: rect.left,
              width: rect.width,
              height: rect.height,
            }}
          />
        </>
      )}

      <div
        ref={popoverRef}
        className={`tour-popover ${compactDock ? "tour-popover-dock" : ""}`}
        style={{
          top: popTop,
          left: popLeft,
          width: popWidth,
        }}
      >
        <div className="tour-head">
          <div className="row" style={{ gap: 6 }}>
            <span className="tour-step-pill">
              <Sparkles size={12} /> 第 {stepIndex + 1} / {steps.length} 步
            </span>
            {step.completed ? (
              <span className="tour-done-pill">
                <CheckCircle2 size={12} /> 本步已完成，可点下一步
              </span>
            ) : (
              <span className="tour-interact-pill">亮框内可直接操作设置</span>
            )}
          </div>
          <button className="tour-close" title="关闭引导" onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className={compactDock ? "tour-dock-body" : ""}>
          <div style={{ flex: 1, minWidth: 0 }}>
            <div className="tour-title">{step.title}</div>
            <div className="tour-desc">{step.description}</div>
            {step.tip && <div className="tour-tip">💡 {step.tip}</div>}
          </div>

          <div className={compactDock ? "tour-dock-footer" : ""}>
            <div className="tour-dots">
              {steps.map((s, idx) => (
                <button
                  key={s.id}
                  type="button"
                  title={`跳到第 ${idx + 1} 步：${s.title}`}
                  onClick={() => onStepChange(idx)}
                  className={`tour-dot ${idx === stepIndex ? "active" : s.completed || idx < stepIndex ? "done" : ""}`}
                />
              ))}
            </div>

            <div className="tour-actions">
              <div className="row" style={{ gap: 6 }}>
                <button
                  className="btn btn-sm"
                  title="仅本次关闭，下次打开软件仍会自动弹出引导"
                  onClick={onClose}
                >
                  关闭
                </button>
                <button
                  className="btn btn-sm"
                  style={{ color: "#64748b" }}
                  title="以后打开软件不再自动弹出，随时可从左侧「小白新手指南」重新打开"
                  onClick={onNeverShow}
                >
                  不再显示
                </button>
              </div>
              <div className="row" style={{ gap: 8 }}>
                {!isFirst && (
                  <button className="btn btn-sm" onClick={() => onStepChange(stepIndex - 1)}>
                    <ArrowLeft size={13} /> 上一步
                  </button>
                )}
                {!isLast ? (
                  <button
                    className={`btn btn-sm ${step.completed ? "btn-success" : "btn-primary"}`}
                    onClick={() => onStepChange(stepIndex + 1)}
                  >
                    下一步 <ArrowRight size={13} />
                  </button>
                ) : (
                  <button className="btn btn-sm btn-success" onClick={onFinish}>
                    完成引导 ✓
                  </button>
                )}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
