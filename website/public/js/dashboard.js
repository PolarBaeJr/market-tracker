(async function () {
  const resp = await fetch('data/snapshots.json', { cache: 'no-cache' });
  if (!resp.ok) {
    document.body.insertAdjacentHTML(
      'afterbegin',
      `<p style="padding:24px;color:#c00">Could not load data/snapshots.json. Run <code>python3 build_data.py</code>.</p>`
    );
    return;
  }
  const data = await resp.json();
  render(data);
})();

function render(data) {
  document.getElementById('generated-at').textContent =
    'Generated ' + formatTimestamp(data.generated_at);

  renderToday(data);
  renderFxChart(data.series);
  renderOilChart(data.series);
  renderNews((data.latest && data.latest.news) || []);
}

function formatTimestamp(iso) {
  if (!iso) return '';
  try {
    const d = new Date(iso);
    return d.toLocaleString();
  } catch (_) {
    return iso;
  }
}

function fmt(v, digits) {
  if (v === null || v === undefined || Number.isNaN(v)) return 'unavailable';
  return Number(v).toFixed(digits);
}

function renderToday(data) {
  const latest = data.latest || {};
  const rates = latest.rates || {};
  const wise = latest.wise || {};
  const oil = latest.oil || {};
  const windows = data.windows || [];

  const fxEl = document.getElementById('today-fx');
  if (rates['HKD/CAD'] !== undefined || rates['USD/CAD'] !== undefined) {
    const asOf = rates.date ? `As of ${rates.date}. ` : '';
    fxEl.textContent =
      `${asOf}HKD/CAD is ${fmt(rates['HKD/CAD'], 5)} (1 HKD = ${fmt(rates['HKD/CAD'], 5)} CAD). ` +
      `USD/CAD is ${fmt(rates['USD/CAD'], 4)}.`;
  } else {
    fxEl.textContent = 'BoC rates unavailable.';
  }

  const wiseEl = document.getElementById('today-wise');
  if (wise && wise.mid_rate !== undefined && wise.mid_rate !== null) {
    if (wise.effective_rate && wise.fee_hkd !== null && wise.received_cad !== null) {
      wiseEl.textContent =
        `Mid-market ${fmt(wise.mid_rate, 5)} HKD/CAD. ` +
        `A ${wise.send_amount_hkd} HKD transfer would cost ${fmt(wise.fee_hkd, 2)} HKD ` +
        `and arrive as ${fmt(wise.received_cad, 2)} CAD, an effective rate of ${fmt(wise.effective_rate, 5)}.`;
    } else {
      wiseEl.textContent = `Mid-market ${fmt(wise.mid_rate, 5)} HKD/CAD; fee data unavailable.`;
    }
  } else {
    wiseEl.textContent = 'Wise quote unavailable.';
  }

  const oilEl = document.getElementById('today-oil');
  const wti = oil.WTI || {};
  const brent = oil.Brent || {};
  if (wti.price !== undefined || brent.price !== undefined) {
    oilEl.textContent =
      `WTI ${fmt(wti.price, 2)} (${fmtPct(wti.change_pct)}). ` +
      `Brent ${fmt(brent.price, 2)} (${fmtPct(brent.change_pct)}).`;
  } else {
    oilEl.textContent = 'Oil prices unavailable.';
  }

  document.getElementById('today-windows').textContent = windowsProse(windows);
}

function fmtPct(v) {
  if (v === null || v === undefined || Number.isNaN(v)) return 'n/a';
  const sign = v >= 0 ? '+' : '';
  return `${sign}${v.toFixed(2)}%`;
}

function windowsProse(windows) {
  if (!windows || !windows.length) return 'No history yet.';
  const buckets = { best: [], worst: [], median: [] };
  const sparse = [];
  for (const w of windows) {
    if (w.rank === null || w.rank === undefined) {
      sparse.push(w);
      continue;
    }
    if (w.available_days < w.days) {
      sparse.push(w);
      continue;
    }
    if (buckets[w.rank]) buckets[w.rank].push(w.days);
  }
  const parts = [];
  for (const label of ['best', 'worst', 'median']) {
    const days = buckets[label];
    if (!days.length) continue;
    parts.push(`${label} in the last ${days.join(' and ')} days`);
  }
  let s1 = '';
  if (parts.length) s1 = `Today's HKD/CAD is ${parts.join(', ')}.`;
  let s2 = '';
  if (sparse.length) {
    const bits = sparse.map(w => `${w.days}-day window has only ${w.available_days} day${w.available_days === 1 ? '' : 's'} of history`);
    s2 = ` The ${bits.join('; the ')}.`;
  }
  return (s1 + s2).trim() || 'Rolling-window context unavailable.';
}

function renderFxChart(series) {
  const ctx = document.getElementById('fx-chart').getContext('2d');
  const labels = series.map(s => s.date);
  const values = series.map(s => s.cad_hkd);
  new Chart(ctx, {
    type: 'line',
    data: {
      labels,
      datasets: [{
        label: 'HKD/CAD',
        data: values,
        borderColor: '#3b82f6',
        backgroundColor: 'rgba(59,130,246,0.15)',
        tension: 0.2,
        spanGaps: true,
      }],
    },
    options: {
      responsive: true,
      maintainAspectRatio: false,
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            label: (item) => `${item.label}: ${item.parsed.y}`,
          },
        },
      },
      scales: {
        x: { type: 'category' },
        y: { ticks: { precision: 5 } },
      },
    },
  });
}

function renderOilChart(series) {
  const ctx = document.getElementById('oil-chart').getContext('2d');
  const labels = series.map(s => s.date);
  new Chart(ctx, {
    type: 'line',
    data: {
      labels,
      datasets: [
        {
          label: 'WTI',
          data: series.map(s => s.wti),
          borderColor: '#ef4444',
          backgroundColor: 'rgba(239,68,68,0.15)',
          tension: 0.2,
          spanGaps: true,
        },
        {
          label: 'Brent',
          data: series.map(s => s.brent),
          borderColor: '#10b981',
          backgroundColor: 'rgba(16,185,129,0.15)',
          tension: 0.2,
          spanGaps: true,
        },
      ],
    },
    options: {
      responsive: true,
      maintainAspectRatio: false,
      plugins: {
        tooltip: {
          callbacks: {
            label: (item) => `${item.dataset.label} ${item.label}: ${item.parsed.y}`,
          },
        },
      },
      scales: { x: { type: 'category' } },
    },
  });
}

function renderNews(news) {
  const root = document.getElementById('news-body');
  root.innerHTML = '';
  if (!news.length) {
    root.textContent = 'No headlines.';
    return;
  }
  const byTopic = new Map();
  for (const h of news) {
    const t = h.topic || 'General';
    if (!byTopic.has(t)) byTopic.set(t, []);
    byTopic.get(t).push(h);
  }
  for (const [topic, items] of byTopic) {
    const h3 = document.createElement('h3');
    h3.textContent = topic;
    root.appendChild(h3);
    const ul = document.createElement('ul');
    for (const h of items) {
      const li = document.createElement('li');
      const a = document.createElement('a');
      a.href = h.link || '#';
      a.target = '_blank';
      a.rel = 'noopener';
      a.textContent = h.title;
      li.appendChild(a);
      if (h.source) {
        const span = document.createElement('span');
        span.style.color = 'var(--muted)';
        span.textContent = ` (${h.source})`;
        li.appendChild(span);
      }
      ul.appendChild(li);
    }
    root.appendChild(ul);
  }
}
