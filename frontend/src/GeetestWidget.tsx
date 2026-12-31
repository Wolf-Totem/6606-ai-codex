import React, { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { CaptchaPayload } from "./api";

interface Geetest4Instance {
  appendTo: (container: HTMLElement | string) => Geetest4Instance;
  getValidate: () => CaptchaPayload | false | undefined;
  reset: () => void;
  destroy: () => void;
  onReady: (callback: () => void) => Geetest4Instance;
  onSuccess: (callback: () => void) => Geetest4Instance;
  onError: (callback: (err: { code?: string; msg?: string }) => void) => Geetest4Instance;
}

interface Geetest4Config {
  captchaId: string;
  product?: "float" | "popup" | "bind";
  language?: string;
  protocol?: "http://" | "https://";
  nativeButton?: { width?: string; height?: string };
  timeout?: number;
  onError?: (err: { code?: string; msg?: string }) => void;
}

declare global {
  interface Window {
    initGeetest4?: (
      config: Geetest4Config,
      callback: (captchaObj: Geetest4Instance) => void
    ) => void;
  }
}

const GEETEST4_SCRIPT_ID = "geetest-v4-sdk";
const GEETEST4_SCRIPT_SRC = "https://static.geetest.com/v4/gt4.js";

let geetestScriptPromise: Promise<void> | null = null;

function loadGeetest4Script(): Promise<void> {
  if (typeof window === "undefined") {
    return Promise.reject(new Error("窗口环境未就绪"));
  }
  if (typeof window.initGeetest4 === "function") {
    return Promise.resolve();
  }
  if (geetestScriptPromise) {
    return geetestScriptPromise;
  }
  geetestScriptPromise = new Promise<void>((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(`#${GEETEST4_SCRIPT_ID}`);
    if (existing) {
      if (typeof window.initGeetest4 === "function") {
        resolve();
        return;
      }
      existing.addEventListener(
        "load",
        () => {
          if (typeof window.initGeetest4 === "function") {
            resolve();
          } else {
            geetestScriptPromise = null;
            reject(new Error("极验验证脚本初始化失败"));
          }
        },
        { once: true }
      );
      existing.addEventListener(
        "error",
        () => {
          geetestScriptPromise = null;
          reject(new Error("极验验证脚本加载失败"));
        },
        { once: true }
      );
      return;
    }

    const script = document.createElement("script");
    script.id = GEETEST4_SCRIPT_ID;
    script.src = GEETEST4_SCRIPT_SRC;
    script.async = true;
    script.defer = true;
    script.addEventListener(
      "load",
      () => {
        if (typeof window.initGeetest4 === "function") {
          resolve();
        } else {
          geetestScriptPromise = null;
          reject(new Error("极验验证脚本初始化失败"));
        }
      },
      { once: true }
    );
    script.addEventListener(
      "error",
      () => {
        script.remove();
        geetestScriptPromise = null;
        reject(new Error("极验验证脚本加载失败"));
      },
      { once: true }
    );
    document.head.appendChild(script);
  });
  return geetestScriptPromise;
}

function isValidGeetest(v: unknown): v is CaptchaPayload {
  if (!v || typeof v !== "object") return false;
  const c = v as Record<string, unknown>;
  return (
    typeof c.lot_number === "string" &&
    c.lot_number.trim().length > 0 &&
    typeof c.captcha_output === "string" &&
    c.captcha_output.trim().length > 0 &&
    typeof c.pass_token === "string" &&
    c.pass_token.trim().length > 0 &&
    typeof c.gen_time === "string" &&
    c.gen_time.trim().length > 0
  );
}

interface GeetestWidgetProps {
  captchaId: string;
  onVerify: (payload: CaptchaPayload) => void;
  onExpire?: () => void;
  onError?: (msg: string) => void;
  resetSignal?: number;
}

export default function GeetestWidget({
  captchaId,
  onVerify,
  onExpire,
  onError,
  resetSignal = 0,
}: GeetestWidgetProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<Geetest4Instance | null>(null);
  const initialResetRef = useRef(resetSignal);
  const onVerifyRef = useRef(onVerify);
  const onExpireRef = useRef(onExpire);
  const onErrorRef = useRef(onError);

  const [ready, setReady] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [retryCount, setRetryCount] = useState(0);

  onVerifyRef.current = onVerify;
  onExpireRef.current = onExpire;
  onErrorRef.current = onError;

  useEffect(() => {
    let cancelled = false;
    const container = containerRef.current;
    setReady(false);
    setLoadError(null);

    const trimmed = captchaId.trim();
    if (!trimmed || !container) return undefined;

    const handleErr = (err?: { code?: string; msg?: string }) => {
      if (cancelled) return;
      const detail = [err?.code, err?.msg].filter(Boolean).join(": ");
      const message = `极验人机验证加载异常${detail ? `（${detail}）` : ""}，请点重试或改用上方浏览器一键授权`;
      setLoadError(message);
      onExpireRef.current?.();
      onErrorRef.current?.(message);
    };

    loadGeetest4Script()
      .then(() => {
        if (cancelled || !window.initGeetest4) return;
        container.innerHTML = "";
        window.initGeetest4(
          {
            captchaId: trimmed,
            product: "float",
            language: "zho",
            protocol: "https://",
            nativeButton: { width: "100%", height: "42px" },
            onError: handleErr,
          },
          (captchaObj) => {
            if (cancelled) {
              try {
                captchaObj.destroy();
              } catch {}
              return;
            }
            instanceRef.current = captchaObj;
            captchaObj.appendTo(container);
            captchaObj.onReady(() => {
              if (!cancelled) setReady(true);
            });
            captchaObj.onSuccess(() => {
              const val = captchaObj.getValidate();
              if (isValidGeetest(val)) {
                onVerifyRef.current({
                  lot_number: val.lot_number,
                  captcha_output: val.captcha_output,
                  pass_token: val.pass_token,
                  gen_time: val.gen_time,
                });
              }
            });
            captchaObj.onError(handleErr);
          }
        );
      })
      .catch(() => {
        if (cancelled) return;
        const message = "极验验证脚本加载失败（可能是网络波动），请点右侧重试或使用浏览器一键授权";
        setLoadError(message);
        onErrorRef.current?.(message);
      });

    return () => {
      cancelled = true;
      const inst = instanceRef.current;
      instanceRef.current = null;
      if (inst) {
        try {
          inst.destroy();
        } catch {}
      }
      container.innerHTML = "";
    };
  }, [captchaId, retryCount]);

  useEffect(() => {
    if (resetSignal === initialResetRef.current) return;
    initialResetRef.current = resetSignal;
    if (instanceRef.current) {
      try {
        instanceRef.current.reset();
      } catch {}
    }
    onExpireRef.current?.();
  }, [resetSignal]);

  return (
    <div className="geetest-box">
      {!ready && !loadError && (
        <div className="geetest-loading">正在加载极验安全验证...</div>
      )}
      {loadError && (
        <div className="geetest-error">
          <span>{loadError}</span>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => setRetryCount((v) => v + 1)}
          >
            <RefreshCw size={12} /> 重试
          </button>
        </div>
      )}
      <div
        ref={containerRef}
        style={{
          width: "100%",
          opacity: !ready && !loadError ? 0 : 1,
          pointerEvents: !ready && !loadError ? "none" : "auto",
          display: loadError ? "none" : "block",
        }}
      />
    </div>
  );
}
