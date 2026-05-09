import type { CSSProperties } from "react";
import { formatMoney, formatRate, formatRelativeTime } from "@/lib/marketData";
import type { Snapshot } from "@/types";

type Props = {
  wise: Snapshot["wise"];
};

export function WisePanel({ wise }: Props) {
  const spreadPct = ((wise.effective_rate - wise.mid_rate) / wise.mid_rate) * 100;
  const gapPct = Math.min(20, Math.abs(spreadPct) * 6);

  return (
    <section className="panel panel--wise" aria-labelledby="wise-heading">
      <header className="panel__head">
        <div className="panel__head-left">
          <h2 id="wise-heading" className="panel__title">Wise quote</h2>
          <p className="panel__sub">Live transfer estimate.</p>
        </div>
        <span className="panel__head-meta">{formatRelativeTime(wise.fetched_at)}</span>
      </header>

      <div className="wise">
        <div className="wise__flow">
          <div className="wise__flow-step wise__flow-step--send">
            <span className="wise__flow-label">You send</span>
            <span className="wise__flow-amount num">{formatMoney(wise.send_amount_hkd, 0)}</span>
            <span className="wise__flow-ccy">HKD</span>
          </div>
          <div className="wise__flow-fee">
            <span className="wise__flow-fee-line" aria-hidden="true"></span>
            <span className="wise__flow-fee-label">Fee</span>
            <span className="wise__flow-fee-amount num">−{formatMoney(wise.fee_hkd, 2)} HKD</span>
          </div>
          <div className="wise__flow-step wise__flow-step--receive">
            <span className="wise__flow-label">You receive</span>
            <span className="wise__flow-amount num">{formatMoney(wise.received_cad, 2)}</span>
            <span className="wise__flow-ccy">CAD</span>
          </div>
        </div>

        <div className="wise__spread">
          <div className="wise__spread-row">
            <span className="wise__spread-key">Mid market</span>
            <span className="wise__spread-val num">{formatRate(wise.mid_rate, 5)}</span>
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
            <span className="wise__spread-val num">{formatRate(wise.effective_rate, 5)}</span>
          </div>
          <div className="wise__spread-foot">
            {(spreadPct > 0 ? "+" : "−") + Math.abs(spreadPct).toFixed(2) + "%"} versus mid
          </div>
        </div>
      </div>
    </section>
  );
}
