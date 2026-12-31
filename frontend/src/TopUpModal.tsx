import React, { useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  ExternalLink,
  Gift,
  QrCode,
  RefreshCw,
  Wallet,
  X,
} from "lucide-react";
import {
  AccountBalance,
  api,
  DashboardState,
  HuifuOrder,
  SiteView,
  TopUpInfo,
} from "./api";

interface TopUpModalProps {
  open: boolean;
  site: SiteView;
  balance?: AccountBalance;
  onClose: () => void;
  onDashboardUpdate: (d: DashboardState) => void;
  onNotify: (kind: "ok" | "err" | "warn", text: string) => void;
}

export default function TopUpModal({
  open,
  site,
  balance,
  onClose,
  onDashboardUpdate,
  onNotify,
}: TopUpModalProps) {
  const [loading, setLoading] = useState(false);
  const [info, setInfo] = useState<TopUpInfo | null>(null);
  const [loadErr, setLoadErr] = useState("");
  const [mode, setMode] = useState<"alipay" | "redeem">("alipay");

  // 支付宝扫码状态
  const [amountInput, setAmountInput] = useState("20");
  const [previewPay, setPreviewPay] = useState("");
  const [previewErr, setPreviewErr] = useState("");
  const [creatingOrder, setCreatingOrder] = useState(false);
  const [order, setOrder] = useState<HuifuOrder | null>(null);
  const [orderStatus, setOrderStatus] = useState<"pending" | "success" | "failed" | "closed">("pending");
  const [orderMsg, setOrderMsg] = useState("");
  const [checkingOrder, setCheckingOrder] = useState(false);

  // 兑换码状态
  const [redeemCode, setRedeemCode] = useState("");
  const [redeeming, setRedeeming] = useState(false);
  const [refreshingBal, setRefreshingBal] = useState(false);

  const pollRef = useRef<number | null>(null);
  const brand = site.brand_name || "6606.ai";
  const symbol = balance?.currency_symbol || site.currency_symbol || "¥";
  const siteBase = (site.site_url || "").replace(/\/+$/, "");

  const stopPolling = () => {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  };

  useEffect(() => {
    if (!open) {
      stopPolling();
      setOrder(null);
      setOrderStatus("pending");
      setOrderMsg("");
      setPreviewErr("");
      return;
    }
    setLoading(true);
    setLoadErr("");
    api
      .getTopUpInfo()
      .then((res) => {
        setInfo(res);
        if (!res.enable_huifu_topup && res.enable_redemption) {
          setMode("redeem");
        } else {
          setMode("alipay");
        }
        const opts = res.amount_options || [];
        if (opts.length > 0) {
          const def = opts.find((v) => v >= Math.max(res.huifu_min_topup || 1, 10)) || opts[0];
          setAmountInput(String(def));
        }
      })
      .catch((e: any) => {
        setLoadErr(String(e?.message || e));
      })
      .finally(() => setLoading(false));

    return () => {
      stopPolling();
    };
  }, [open]);

  // 实时试算实付金额（含折扣与分组系数）
  useEffect(() => {
    if (!open || !info?.enable_huifu_topup || mode !== "alipay" || order) return;
    const val = parseInt(amountInput.trim(), 10);
    const minVal = info.huifu_min_topup || 1;
    if (!Number.isFinite(val) || val < minVal) {
      setPreviewPay("");
      setPreviewErr(val > 0 ? `单笔最低充值 ${minVal}` : "");
      return;
    }
    setPreviewErr("");
    const t = window.setTimeout(() => {
      api
        .previewHuifuAmount(val)
        .then((p) => {
          setPreviewPay(p);
          setPreviewErr("");
        })
        .catch((e: any) => {
          setPreviewPay("");
          setPreviewErr(String(e?.message || e));
        });
    }, 260);
    return () => window.clearTimeout(t);
  }, [open, info, mode, amountInput, order]);

  // 生成二维码后每 3 秒自动查单，支付成功立即停止并刷新余额
  useEffect(() => {
    if (!open || !order || orderStatus !== "pending") {
      stopPolling();
      return;
    }
    const tradeNo = order.trade_no;
    pollRef.current = window.setInterval(async () => {
      try {
        const res = await api.queryHuifuOrder(tradeNo);
        if (res.paid) {
          stopPolling();
          setOrderStatus("success");
          setOrderMsg(res.message);
          onDashboardUpdate(res.dashboard);
          onNotify("ok", res.message);
        } else if (res.status === "failed" || res.status === "closed") {
          stopPolling();
          setOrderStatus(res.status);
          setOrderMsg(res.message);
        }
      } catch {
        // 单次网络波动静默跳过，等待下轮查单
      }
    }, 3000);
    return () => stopPolling();
  }, [open, order, orderStatus]);

  if (!open) return null;

  const handleRefreshBalance = async () => {
    setRefreshingBal(true);
    try {
      const res = await api.refreshAccountBalance();
      onDashboardUpdate(res.dashboard);
      onNotify("ok", res.message);
    } catch (e: any) {
      onNotify("err", String(e?.message || e));
    } finally {
      setRefreshingBal(false);
    }
  };

  const handleCreateOrder = async () => {
    const val = parseInt(amountInput.trim(), 10);
    const minVal = info?.huifu_min_topup || 1;
    if (!Number.isFinite(val) || val < minVal) {
      onNotify("warn", `请输入不小于 ${minVal} 的整数充值金额`);
      return;
    }
    setCreatingOrder(true);
    setOrderMsg("");
    try {
      const created = await api.createHuifuAlipayOrder(val);
      setOrder(created);
      setOrderStatus("pending");
      setOrderMsg("请使用手机支付宝扫码支付，付款后约 2～5 秒自动到账并刷新余额。");
    } catch (e: any) {
      onNotify("err", String(e?.message || e));
    } finally {
      setCreatingOrder(false);
    }
  };

  const handleManualQuery = async () => {
    if (!order) return;
    setCheckingOrder(true);
    try {
      const res = await api.queryHuifuOrder(order.trade_no);
      if (res.paid) {
        stopPolling();
        setOrderStatus("success");
        setOrderMsg(res.message);
        onDashboardUpdate(res.dashboard);
        onNotify("ok", res.message);
      } else {
        setOrderMsg(res.message || "尚未检测到付款完成，如刚付完请稍等 2 秒再点查单。");
        if (res.status === "failed" || res.status === "closed") {
          stopPolling();
          setOrderStatus(res.status);
        }
      }
    } catch (e: any) {
      onNotify("err", String(e?.message || e));
    } finally {
      setCheckingOrder(false);
    }
  };

  const handleCancelOrder = async () => {
    const tradeNo = order?.trade_no;
    stopPolling();
    setOrder(null);
    setOrderStatus("pending");
    setOrderMsg("");
    if (tradeNo && orderStatus === "pending") {
      try {
        await api.closeHuifuOrder(tradeNo);
      } catch {
        // 忽略关闭失败，不影响重新下单
      }
    }
  };

  const handleCloseModal = () => {
    if (order && orderStatus === "pending") {
      api.closeHuifuOrder(order.trade_no).catch(() => {});
    }
    stopPolling();
    onClose();
  };

  const handleRedeem = async () => {
    if (!redeemCode.trim()) {
      onNotify("warn", "请先粘贴兑换码");
      return;
    }
    setRedeeming(true);
    try {
      const res = await api.redeemTopUpCode(redeemCode.trim());
      setRedeemCode("");
      onDashboardUpdate(res.dashboard);
      onNotify("ok", res.message);
    } catch (e: any) {
      onNotify("err", String(e?.message || e));
    } finally {
      setRedeeming(false);
    }
  };

  const extraLinks = [
    ...(info?.topup_links || []),
    ...(info?.topup_link && !(info.topup_links || []).some((l) => l.url === info.topup_link)
      ? [{ name: "发卡平台购买兑换码", url: info.topup_link, description: "购卡后复制兑换码回此处充值" }]
      : []),
  ];

  return (
    <div className="modal-mask" onClick={handleCloseModal}>
      <div className="modal-card" style={{ maxWidth: 580 }} onClick={(e) => e.stopPropagation()}>
        <div className="row" style={{ justifyContent: "space-between", marginBottom: 12 }}>
          <div className="card-title" style={{ margin: 0, fontSize: 17.5 }}>
            <Wallet size={19} color="#2563eb" /> {brand} 账户充值与余额
          </div>
          <button className="btn btn-sm" onClick={handleCloseModal}>
            <X size={14} /> 关闭
          </button>
        </div>

        {/* 实时余额条 */}
        <div className="balance-summary-strip">
          <div>
            <div style={{ fontSize: 12, color: "#475569" }}>
              当前可用余额（账号：{balance?.username || "已登录"}）
            </div>
            <div className="balance-big-num">{balance?.balance_text || `${symbol}0.00`}</div>
            <div style={{ fontSize: 11.5, color: "#64748b", marginTop: 2 }}>
              累计已用：{balance?.used_text || `${symbol}0.00`} · 累计调用：{balance?.request_count ?? 0} 次
            </div>
          </div>
          <button className="btn btn-sm" disabled={refreshingBal} onClick={handleRefreshBalance}>
            <RefreshCw size={13} /> {refreshingBal ? "刷新中..." : "刷新余额"}
          </button>
        </div>

        {balance?.recharge_disabled && (
          <div className="toast warn" style={{ marginBottom: 12 }}>
            <span>当前账号已被管理员限制在线充值，如有疑问请联系 {brand} 客服。</span>
          </div>
        )}

        {info?.topup_notice_enabled && info.topup_notice_text && (
          <div
            style={{
              background: "#fffbeb",
              border: "1px solid #fde68a",
              borderRadius: 10,
              padding: "8px 12px",
              marginBottom: 12,
              fontSize: 12.5,
              color: "#92400e",
              whiteSpace: "pre-wrap",
            }}
          >
            {info.topup_notice_text}
          </div>
        )}

        {loading ? (
          <div style={{ padding: 28, textAlign: "center", color: "#64748b" }}>
            正在读取 {brand} 可用的充值方式...
          </div>
        ) : loadErr ? (
          <div className="toast err" style={{ marginBottom: 12 }}>
            <span>{loadErr}</span>
          </div>
        ) : (
          <>
            <div className="seg-tabs" style={{ marginBottom: 14 }}>
              {info?.enable_huifu_topup && (
                <button
                  className={`seg-tab ${mode === "alipay" ? "active" : ""}`}
                  onClick={() => setMode("alipay")}
                >
                  <QrCode size={13} style={{ verticalAlign: "-2px", marginRight: 4 }} />
                  支付宝扫码直充（秒到账）
                </button>
              )}
              {info?.enable_redemption && (
                <button
                  className={`seg-tab ${mode === "redeem" ? "active" : ""}`}
                  onClick={() => setMode("redeem")}
                >
                  <Gift size={13} style={{ verticalAlign: "-2px", marginRight: 4 }} />
                  兑换码充值
                </button>
              )}
            </div>

            {mode === "alipay" && info?.enable_huifu_topup && (
              <div>
                {!order ? (
                  <>
                    <div className="field">
                      <label>选择或输入充值额度（单笔最低 {info.huifu_min_topup || 1}）</label>
                      <div className="amount-pills">
                        {(info.amount_options || [10, 20, 50, 100, 200, 500]).map((opt) => {
                          const disc = info.discount?.[String(opt)];
                          const active = String(opt) === amountInput.trim();
                          return (
                            <button
                              key={opt}
                              type="button"
                              className={`amount-pill ${active ? "active" : ""}`}
                              onClick={() => setAmountInput(String(opt))}
                            >
                              <span>
                                {symbol}
                                {opt}
                              </span>
                              {disc && disc > 0 && disc < 1 && (
                                <span className="amount-pill-tag">{(disc * 10).toFixed(1).replace(/\.0$/, "")}折</span>
                              )}
                            </button>
                          );
                        })}
                      </div>
                      <div className="row" style={{ marginTop: 10 }}>
                        <input
                          type="number"
                          min={info.huifu_min_topup || 1}
                          step={1}
                          className="input"
                          style={{ maxWidth: 180 }}
                          placeholder={`输入整数金额（≥${info.huifu_min_topup || 1}）`}
                          value={amountInput}
                          onChange={(e) => setAmountInput(e.target.value)}
                        />
                        <div style={{ fontSize: 13, color: "#334155", flex: 1 }}>
                          {previewErr ? (
                            <span style={{ color: "#dc2626" }}>{previewErr}</span>
                          ) : previewPay ? (
                            <>
                              实付人民币：<strong style={{ color: "#1d4ed8", fontSize: 16 }}>¥{previewPay}</strong>
                            </>
                          ) : (
                            <span style={{ color: "#64748b" }}>选择或输入金额后自动试算实付</span>
                          )}
                        </div>
                      </div>
                    </div>

                    <button
                      className="btn btn-primary"
                      style={{ width: "100%", padding: "11px 16px", fontSize: 14.5 }}
                      disabled={creatingOrder || !!previewErr || !!balance?.recharge_disabled}
                      onClick={handleCreateOrder}
                    >
                      <QrCode size={16} />{" "}
                      {creatingOrder
                        ? "正在生成支付宝付款码..."
                        : previewPay
                        ? `生成支付宝付款码（实付 ¥${previewPay}）`
                        : "生成支付宝付款码"}
                    </button>
                  </>
                ) : orderStatus === "success" ? (
                  <div className="qr-pay-box paid">
                    <CheckCircle2 size={44} color="#059669" />
                    <div style={{ fontSize: 17, fontWeight: 800, color: "#065f46", marginTop: 8 }}>
                      充值已成功到账！
                    </div>
                    <div style={{ fontSize: 13, color: "#047857", marginTop: 4 }}>{orderMsg}</div>
                    <div className="row" style={{ justifyContent: "center", marginTop: 14 }}>
                      <button
                        className="btn btn-sm"
                        onClick={() => {
                          setOrder(null);
                          setOrderStatus("pending");
                        }}
                      >
                        继续充值
                      </button>
                      <button className="btn btn-sm btn-primary" onClick={handleCloseModal}>
                        完成并返回
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="qr-pay-box">
                    <div style={{ fontSize: 13.5, fontWeight: 700, color: "#0f172a" }}>
                      请打开手机「支付宝」扫一扫付款
                    </div>
                    <div style={{ fontSize: 22, fontWeight: 800, color: "#1d4ed8", margin: "4px 0 8px" }}>
                      ¥{order.pay_amount}
                    </div>
                    {order.qr_data_url && (
                      <img
                        src={order.qr_data_url}
                        alt="支付宝付款二维码"
                        className="qr-pay-img"
                      />
                    )}
                    <div style={{ fontSize: 12, color: "#475569", marginTop: 8 }}>
                      {orderMsg}
                    </div>
                    <div style={{ fontSize: 11, color: "#94a3b8", marginTop: 4 }}>
                      订单号：<span className="mono">{order.trade_no}</span>（15 分钟内有效）
                    </div>
                    <div className="row" style={{ justifyContent: "center", marginTop: 12 }}>
                      <button
                        className="btn btn-sm btn-primary"
                        disabled={checkingOrder}
                        onClick={handleManualQuery}
                      >
                        <RefreshCw size={13} /> {checkingOrder ? "查单中..." : "我已付款，立即查单"}
                      </button>
                      <button className="btn btn-sm" onClick={handleCancelOrder}>
                        取消订单 / 换金额
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}

            {mode === "redeem" && info?.enable_redemption && (
              <div>
                <div className="field">
                  <label>输入或粘贴兑换码（兑换后立即到账）</label>
                  <div className="row">
                    <input
                      className="input"
                      style={{ flex: 1 }}
                      placeholder="粘贴你的 32 位兑换码..."
                      value={redeemCode}
                      onChange={(e) => setRedeemCode(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !redeeming) handleRedeem();
                      }}
                    />
                    <button
                      className="btn btn-primary"
                      disabled={redeeming || !redeemCode.trim()}
                      onClick={handleRedeem}
                    >
                      <Gift size={15} /> {redeeming ? "兑换中..." : "立即兑换"}
                    </button>
                  </div>
                </div>
              </div>
            )}

            {!info?.enable_huifu_topup && !info?.enable_redemption && (
              <div style={{ fontSize: 13, color: "#475569", padding: "8px 0 12px" }}>
                当前站点未开启桌面端直充或兑换码通道，请点击下方按钮前往网页充值中心完成充值。
              </div>
            )}

            {extraLinks.length > 0 && (
              <div style={{ marginTop: 14, paddingTop: 12, borderTop: "1px solid #e2e8f0" }}>
                <div style={{ fontSize: 12, fontWeight: 700, color: "#475569", marginBottom: 8 }}>
                  官方发卡 / 快捷购卡入口：
                </div>
                <div className="row" style={{ gap: 8 }}>
                  {extraLinks.map((lk, idx) => (
                    <button
                      key={`${lk.url}-${idx}`}
                      className="btn btn-sm"
                      title={lk.description || lk.url}
                      onClick={() => api.openExternalURL(lk.url)}
                    >
                      <ExternalLink size={13} /> {lk.name}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </>
        )}

        <div
          className="row"
          style={{
            justifyContent: "space-between",
            marginTop: 16,
            paddingTop: 12,
            borderTop: "1px solid #e2e8f0",
          }}
        >
          <span style={{ fontSize: 12, color: "#64748b" }}>
            需要其他支付方式或查看历史充值记录？
          </span>
          {siteBase && (
            <button
              className="btn btn-sm"
              onClick={() => api.openExternalURL(`${siteBase}/wallet`)}
            >
              <ExternalLink size={13} /> 打开网页充值中心
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
