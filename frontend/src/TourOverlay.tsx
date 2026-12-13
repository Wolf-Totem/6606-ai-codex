import React, { useEffect, useLayoutEffect, useState } from "react";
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
    const measure = () => {
      if (cancelled) return;
      const el = document.querySelector(`[data-tour="${step.id}"]`) as HTMLElement | null;
      if (!el) {
        setRect(null);
        return;
      }
      el.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      const pad = 6;
      setRect({
        top: Math.max(6, r.top - pad),
        left: Math.max(6, r.left - pad),
        width: Math.min(window.innerWidth - 12, r.width + pad * 2),
        height: Math.min(window.innerHeight - 12, r.height + pad * 2),
      });
    };

    const t1 = window.setTimeout(measure, 90);
    const t2 = window.setTimeout(measure, 320);
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);

    return () => {
      cancelled = true;
      window.clearTimeout(t1);
      window.clearTimeout(t2);
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
    };
  }, [active, stepIndex, step]);

  if (!active || !step) return null;

  const isFirst = stepIndex === 0;
  const isLast = stepIndex === steps.length - 1;

  // 智能计算浮窗位置，始终保证完整显示在窗口内
  const popWidth = 370;
  const popEstHeight = 220;
  let popTop = Math.max(24, window.innerHeight / 2 - popEstHeight / 2);
  let popLeft = Math.max(24, window.innerWidth / 2 - popWidth / 2);

  if (rect) {
    const spaceBelow = window.innerHeight - (rect.top + rect.height);
    const spaceAbove = rect.top;
    const spaceRight = window.innerWidth - (rect.left + rect.width);

    if (spaceBelow >= popEstHeight + 20) {
      popTop = rect.top + rect.height + 14;
      popLeft = Math.min(Math.max(16, rect.left), window.innerWidth - popWidth - 16);
    } else if (spaceAbove >= popEstHeight + 20) {
      popTop = Math.max(16, rect.top - popEstHeight - 14);
      popLeft = Math.min(Math.max(16, rect.left), window.innerWidth - popWidth - 16);
    } else if (spaceRight >= popWidth + 24) {
      popTop = Math.min(Math.max(16, rect.top), window.innerHeight - popEstHeight - 16);
      popLeft = rect.left + rect.width + 14;
    } else {
      popTop = Math.max(16, window.innerHeight - popEstHeight - 20);
      popLeft = Math.max(16, window.innerWidth - popWidth - 20);
    }
  }

  return (
    <div className="tour-root" role="dialog" aria-modal="true">
      {/* 点击空白遮罩不误触底层，保持聚焦引导 */}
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
        className="tour-popover"
        style={{
          top: popTop,
          left: popLeft,
          width: popWidth,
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
