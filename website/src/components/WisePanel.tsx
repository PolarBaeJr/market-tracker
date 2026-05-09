import { useState, type CSSProperties } from "react";
import { formatMoney, formatRate, formatRelativeTime } from "@/lib/marketData";
import type { Snapshot, WiseHigh, WiseTick } from "@/types";

type Props = {
  wise: Snapshot["wise"];
  wiseHigh?: WiseHigh;
  wiseTicks?: WiseTick[];
};

const inputStyle: CSSProperties = {
  background: "transparent",
  border: 0,
  color: "var(--fg-strong)",
  fontFamily: "inherit",
  fontSize: "inherit",
  letterSpacing: "inherit",
  lineHeight: "inherit",
  padding: 0,
  width: "8ch",
  outline: "none",
};

export function WisePanel({ wise, wiseHigh, wiseTicks }: Props) {
  const liveAmount = wise.send_amount_hkd ?? 10000;
  const mid = wise.mid_rate;
  const effective = wise.effective_rate;
  const liveFee = wise.fee_hkd;

  const [hkd, setHkd] = useState<number>(liveAmount);
  const [cad, setCad] = useState<number>(
    typeof effective === "number" ? Number((liveAmount * effective).toFixed(2)) : 0
  );

  function onHkdChange(v: number) {
    setHkd(v);
    if (typeof effective === "number") setCad(Number((v * effective).toFixed(2)));
  }
  function onCadChange(v: number) {
    setCad(v);
    if (typeof effective === "number" && effective > 0) {
      setHkd(Number((v / effective).toFixed(2)));
    }
  }

  const isLive = Math.abs(hkd - liveAmount) < 0.005;
  const scale = liveAmount > 0 ? hkd / liveAmount : 1;
  const fee = isLive
    ? liveFee
    : typeof liveFee === "number"
    ? liveFee * scale
    : null;

  const spreadPct =
    typeof mid === "number" && typeof effective === "number"
      ? ((effective - mid) / mid) * 100
      : null;
  const gapPct = spreadPct === null ? 0 : Math.min(20, Math.abs(spreadPct) * 6);

  return (
    <section className="panel panel--wise" aria-labelledby="wise-heading">
      <header className="panel__head">
        <div className="panel__head-left">
          <h2 id="wise-heading" className="panel__title">Wise quote</h2>
          <p className="panel__sub">
            {isLive ? "Live transfer estimate." : "Estimated from live rate at " + formatMoney(liveAmount, 0) + " HKD."}
          </p>
        </div>
        <span className="panel__head-meta">{formatRelativeTime(wise.fetched_at)}</span>
      </header>

      <div className="wise">
        <div className="wise__flow">
          <div className="wise__flow-step wise__flow-step--send">
            <span className="wise__flow-label">You send</span>
            <input
              className="wise__flow-amount num"
              type="number"
              min={1}
              step={100}
              value={hkd}
              onChange={(e) => {
                const v = Number(e.target.value);
                if (Number.isFinite(v) && v >= 0) onHkdChange(v);
              }}
              aria-label="HKD send amount"
              style={inputStyle}
            />
            <span className="wise__flow-ccy">HKD</span>
          </div>
          <div className="wise__flow-fee">
            <span className="wise__flow-fee-line" aria-hidden="true"></span>
            <span className="wise__flow-fee-label">Fee</span>
            <span className="wise__flow-fee-amount num">
              {typeof fee === "number" ? "−" + formatMoney(fee, 2) + " HKD" : "—"}
            </span>
          </div>
          <div className="wise__flow-step wise__flow-step--receive">
            <span className="wise__flow-label">You receive</span>
            <input
              className="wise__flow-amount num"
              type="number"
              min={0}
              step={10}
              value={cad}
              onChange={(e) => {
                const v = Number(e.target.value);
                if (Number.isFinite(v) && v >= 0) onCadChange(v);
              }}
              aria-label="CAD receive amount"
              style={{ ...inputStyle, textAlign: "right" }}
            />
            <span className="wise__flow-ccy">CAD</span>
          </div>
        </div>

        <div className="wise__spread">
          <div className="wise__spread-row">
            <span className="wise__spread-key">Mid market</span>
            <span className="wise__spread-val num">{formatRate(mid, 5)}</span>
          </div>
          <div className="wise__spread-bar" aria-hidden="true">
            <span className="wise__spread-bar-mid"></span>
            <span
              className="wise__spread-bar-effective"
              style={{ "--gap": gapPct + "%" } as CSSProperties}
            ></span>
          </div>
          <div className="wise__spread-row">
            <span className="wise__spread-key">Effective rate</span>
            <span className="wise__spread-val num">{formatRate(effective, 5)}</span>
          </div>
          <div className="wise__spread-foot">
            {spreadPct === null
              ? "—"
              : (spreadPct > 0 ? "+" : "−") + Math.abs(spreadPct).toFixed(2) + "%"}
            {" "}versus mid
          </div>
          {wiseHigh && typeof wiseHigh.effective_rate === "number" && (
            <div className="wise__spread-row" style={{ marginTop: 8 }}>
              <span className="wise__spread-key">Today's high</span>
              <span className="wise__spread-val num" style={{
                color: typeof effective === "number" && effective >= wiseHigh.effective_rate - 1e-9
                  ? "var(--accent)"
                  : "var(--fg)",
              }}>
                {formatRate(wiseHigh.effective_rate, 5)}
              </span>
            </div>
          )}
          {wiseTicks && wiseTicks.length > 1 && (
            <div className="wise__spread-foot" style={{ marginTop: 4 }}>
              {wiseTicks.length} tick{wiseTicks.length === 1 ? "" : "s"} captured today
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
