import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowLeft, ArrowRight, Sparkles, X } from "lucide-react";

export interface TourStep {
  id: string;
  tab: "home" | "guide" | "keys" | "media" | "settings";
  title: string;
  description: string;
  tip?: string;
}

interface TourOverlayProps {
  active: boolean;
  steps: TourStep[];
  stepIndex: number;
  onStepChange: (index: number) => void;
  onSwitchTab: (tab: TourStep["tab"]) => void;
  onClose: () => void;
  onFinish: () => void;
}

interface RectBox {
  top: number;
  left: number;
  width: number;
  height: number;
}

interface PopSize {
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
  onFinish,
}: TourOverlayProps) {
  const [rect, setRect] = useState<RectBox | null>(null);
  const [popSize, setPopSize] = useState<PopSize>({ width: 370, height: 270 });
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
      if (pr.width > 0 && pr.height > 0) {
        setPopSize((prev) =>
          Math.abs(prev.width - pr.width) > 1 || Math.abs(prev.height - pr.height) > 1
            ? { width: Math.ceil(pr.width), height: Math.ceil(pr.height) }
            : prev
        );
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
        // 使用即时滚动，避免平滑滚动尚未结束时测量坐标漂移导致浮窗偏位
        el.scrollIntoView({ behavior: "auto", block: "center", inline: "nearest" });
      }
      const r = el.getBoundingClientRect();
      const pad = 6;
      setRect({
        top: Math.max(6, r.top - pad),
        left: Math.max(6, r.left - pad),
        width: Math.min(window.innerWidth - 12, r.width + pad * 2),
        height: Math.min(window.innerHeight - 12, r.height + pad * 2),
      });
      measurePopover();
    };

    const onViewportChange = () => measureTarget(false);

    const raf = window.requestAnimationFrame(() => measureTarget(true));
    const t1 = window.setTimeout(() => measureTarget(true), 80);
    const t2 = window.setTimeout(() => measureTarget(false), 220);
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
  }, [active, stepIndex, step]);

  if (!active || !step) return null;

  const isFirst = stepIndex === 0;
  const isLast = stepIndex === steps.length - 1;

  // 按弹窗真实渲染尺寸计算四向候选位置，确保绝不覆盖高亮目标按钮
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const popWidth = Math.min(370, vw - 32);
  const popHeight = popSize.height;
  const gap = 16;
  const edgePad = 16;

  let popTop = clamp(vh / 2 - popHeight / 2, edgePad, vh - popHeight - edgePad);
  let popLeft = clamp(vw / 2 - popWidth / 2, edgePad, vw - popWidth - edgePad);
  let maxHeight: number | undefined = undefined;

  if (rect) {
    const spaceBelow = vh - (rect.top + rect.height) - edgePad;
    const spaceAbove = rect.top - edgePad;
    const spaceRight = vw - (rect.left + rect.width) - edgePad;
    const spaceLeft = rect.left - edgePad;

    const alignedLeft = clamp(rect.left, edgePad, vw - popWidth - edgePad);
    const alignedTop = clamp(rect.top, edgePad, vh - popHeight - edgePad);

    if (spaceBelow >= popHeight + gap) {
      // 放在目标正下方
      popTop = rect.top + rect.height + gap;
      popLeft = alignedLeft;
    } else if (spaceAbove >= popHeight + gap) {
      // 放在目标正上方（严格按真实高度减去 gap，绝不压到下方按钮）
      popTop = rect.top - popHeight - gap;
      popLeft = alignedLeft;
    } else if (spaceRight >= popWidth + gap) {
      // 放在目标右侧
      popTop = alignedTop;
      popLeft = rect.left + rect.width + gap;
    } else if (spaceLeft >= popWidth + gap) {
      // 放在目标左侧
      popTop = alignedTop;
      popLeft = rect.left - popWidth - gap;
    } else {
      // 窗口极小导致四周都不够整张弹窗时，挑剩余空间最大的一侧并限制弹窗高度，依然零遮挡目标
      if (spaceAbove >= spaceBelow && spaceAbove >= 140) {
        maxHeight = Math.max(140, spaceAbove - gap);
        popTop = edgePad;
        popLeft = alignedLeft;
      } else if (spaceBelow >= 140) {
        maxHeight = Math.max(140, spaceBelow - gap);
        popTop = rect.top + rect.height + gap;
        popLeft = alignedLeft;
      } else if (spaceRight >= spaceLeft) {
        popTop = edgePad;
        popLeft = Math.min(rect.left + rect.width + gap, vw - popWidth - edgePad);
      } else {
        popTop = edgePad;
        popLeft = edgePad;
      }
    }
  }

  return (
    <div className="tour-root" role="dialog" aria-modal="true">
      {!rect && <div className="tour-backdrop-full" />}

      {rect && (
        <div
          className="tour-spotlight"
          style={{
            top: rect.top,
            left: rect.left,
            width: rect.width,
            height: rect.height,
          }}
        />
      )}

      <div
        ref={popoverRef}
        className="tour-popover"
        style={{
          top: popTop,
          left: popLeft,
          width: popWidth,
          maxHeight,
          overflowY: maxHeight ? "auto" : undefined,
        }}
      >
        <div className="tour-head">
          <span className="tour-step-pill">
            <Sparkles size={12} /> 第 {stepIndex + 1} / {steps.length} 步
          </span>
          <button className="tour-close" title="关闭引导" onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="tour-title">{step.title}</div>
        <div className="tour-desc">{step.description}</div>
        {step.tip && <div className="tour-tip">💡 {step.tip}</div>}

        <div className="tour-dots">
          {steps.map((s, idx) => (
            <span
              key={s.id}
              className={`tour-dot ${idx === stepIndex ? "active" : idx < stepIndex ? "done" : ""}`}
            />
          ))}
        </div>

        <div className="tour-actions">
          <button className="btn btn-sm" onClick={onClose}>
            关闭引导
          </button>
          <div className="row" style={{ gap: 8 }}>
            {!isFirst && (
              <button className="btn btn-sm" onClick={() => onStepChange(stepIndex - 1)}>
                <ArrowLeft size={13} /> 上一步
              </button>
            )}
            {!isLast ? (
              <button className="btn btn-sm btn-primary" onClick={() => onStepChange(stepIndex + 1)}>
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
  );
}
