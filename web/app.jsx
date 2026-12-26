import { Settings, t, en } from './settings';
import { zone, wall, reportPeriod, serialReports } from './dates.mjs';
import { Settings as Gear } from 'lucide-react';
import { createRoot } from 'react-dom/client';
import { useEffect, useState, useRef } from 'react';
import { Select, ZenProvider } from '@umami/react-zen';
import {
  Chart,
  BarController,
  BarElement,
  LinearScale,
  CategoryScale,
  Tooltip,
  Legend,
} from 'chart.js';
import {
  ChartPie,
  Clock,
  User,
  Zap,
  LogOut,
  Moon,
  Sun,
  RefreshCw,
} from 'lucide-react';
import { MetricIcon } from './icons';
import Logo from '@/components/svg/Logo';
import { MetricCard } from '@/components/metrics/MetricCard';
import { THEME_COLORS } from '@/lib/constants';
import { percentFilter } from '@/lib/filters';
import { formatLongNumber, formatShortTime } from '@/lib/format';
import '@umami/react-zen/styles.full.css';
import '@/app/global.css';
import './app.css';

Chart.register(BarController, BarElement, LinearScale, CategoryScale, Tooltip, Legend);

async function api(path, body, signal) {
  const res = await fetch('/api/' + path, {
    signal,
    ...(body && {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  });
  if (!res.ok) throw new Error(String(res.status));
  return res.status === 204 ? null : res.json();
}

function Login({ onLogin }) {
  const [error, setError] = useState('');
  async function submit(e) {
    e.preventDefault();
    try {
      await api('auth/login', Object.fromEntries(new FormData(e.target)));
      onLogin();
    } catch (e) {
      setError(
        e.message === '429'
          ? t('请稍后再试', 'Try again later')
          : t(
              '登录失败，请检查账号、密码和双重验证设置',
              'Check your credentials and two-factor settings',
            ),
      );
    }
  }
  return (
    <div className="center">
      <form className="panel login" onSubmit={submit}>
        <strong className="brand">
          <Logo />
          umami
        </strong>
        <label>
          {t('用户名', 'Username')}
          <input autoComplete="username" name="username" required />
        </label>
        <label>
          {t('密码', 'Password')}
          <input autoComplete="current-password" name="password" type="password" required />
        </label>
        {error && <p role="alert">{error}</p>}
        <button className="primary">{t('登录', 'Sign in')}</button>
      </form>
    </div>
  );
}

function Summary({ stats }) {
  const metrics = [
    [t('访客', 'Visitors'), (s) => s.visitors],
    [t('访问次数', 'Visits'), (s) => s.visits],
    [t('浏览量', 'Views'), (s) => s.pageviews],
    [
      t('跳出率', 'Bounce rate'),
      (s) => (s.visits ? (100 * s.bounces) / s.visits : 0),
      (n) => Math.round(n) + '%',
    ],
    [
      t('平均访问时长', 'Average visit duration'),
      (s) => (s.visits ? s.totaltime / s.visits : 0),
      (n) => formatShortTime(Math.abs(Math.round(n)), ['h', 'm', 's'], ' '),
    ],
  ];
  return (
    <div className="summary">
      {metrics.map(([label, value, formatValue]) => (
        <MetricCard
          key={label}
          bordered={false}
          label={label}
          value={value(stats)}
          showChange
          reverseColors={label === t('跳出率', 'Bounce rate')}
          change={value(stats) - value(stats.comparison)}
          formatValue={formatValue || formatLongNumber}
        />
      ))}
    </div>
  );
}

function Trend({ data, start, end, hour, dark }) {
  const canvas = useRef();
  useEffect(() => {
    const dates = [];
    const step = hour ? 3600000 : 86400000;
    const last = wall(end);
    for (let x = Math.floor(wall(start) / step) * step; x <= last; x += step)
      dates.push(new Date(x).toISOString().replace('.000', ''));
    const { primary, text: color, line } = THEME_COLORS[dark ? 'dark' : 'light'];
    const blue = (opacity) => primary + Math.round(255 * opacity).toString(16).padStart(2, '0');
    const series = (rows, label, opacity) => {
      const lookup = new Map(rows.map((row) => [row.x, row.y]));
      return {
        label,
        backgroundColor: blue(opacity),
        borderColor: blue(opacity + 0.3),
        hoverBackgroundColor: blue(opacity + 0.3),
        hoverBorderColor: primary,
        borderWidth: 1,
        data: dates.map((x) => lookup.get(x) || 0),
        grouped: false,
        barPercentage: 0.9,
        categoryPercentage: 0.9,
      };
    };
    const chart = new Chart(canvas.current, {
      type: 'bar',
      data: {
        labels: dates.map((x) => (hour ? x.slice(11, 16) : x.slice(5, 10))),
        datasets: [
          series(data.sessions, t('访客', 'Visitors'), 0.6),
          series(data.pageviews, t('浏览量', 'Views'), 0.4),
        ],
      },
      options: {
        maintainAspectRatio: false,
        interaction: { mode: 'index', intersect: false },
        plugins: {
          legend: {
            position: 'bottom',
            labels: {
              color: dark ? '#eee' : '#191919',
              usePointStyle: true,
              boxHeight: 5,
              boxWidth: 10,
              generateLabels(chart) {
                return Legend.defaults.labels.generateLabels(chart).map((item) => ({
                  ...item,
                  fillStyle: blue(item.datasetIndex === 0 ? 0.8 : 0.6),
                  lineWidth: 0,
                }));
              },
            },
          },
        },
        scales: {
          x: {
            border: { color: line },
            grid: { display: false },
            ticks: { color, maxRotation: 0, maxTicksLimit: 12 },
          },
          y: {
            beginAtZero: true,
            border: { color: line },
            grid: { color: line },
            ticks: { color, precision: 0 },
          },
        },
      },
    });
    return () => chart.destroy();
  }, [data, dark, start, end, hour]);
  return (
    <div className="panel trend">
      <canvas ref={canvas} aria-label={t('访客与浏览量趋势', 'Visitors and views')} />
    </div>
  );
}

const groups = [
  { path: t('页面', 'Pages'), title: t('页面标题', 'Titles'), hostname: t('主机名', 'Hosts') },
  {
    referrer: t('来源', 'Referrers'),
    utmSource: t('UTM 来源', 'UTM source'),
    utmMedium: t('媒介', 'Medium'),
    utmCampaign: t('活动', 'Campaign'),
  },
  {
    browser: t('浏览器', 'Browsers'),
    os: t('操作系统', 'OS'),
    device: t('设备', 'Devices'),
    screen: t('屏幕', 'Screens'),
  },
  {
    country: t('国家', 'Countries'),
    region: t('地区', 'Regions'),
    city: t('城市', 'Cities'),
    language: t('语言', 'Languages'),
  },
];
function Ranking({ group, load, filter }) {
  const [key, setKey] = useState(Object.keys(group)[0]);
  const [rows, setRows] = useState(null);
  useEffect(() => {
    let alive = true;
    setRows(null);
    load('metrics&type=' + key + '&limit=100')
      .then((r) => {
        if (alive) setRows(percentFilter(r));
      })
      .catch(() => {
        if (alive) setRows(false);
      });
    return () => {
      alive = false;
    };
  }, [key, load]);
  const regionNames = new Intl.DisplayNames([en ? 'en' : 'zh-CN'], { type: 'region' });
  return (
    <section className="panel ranking">
      <header>
        {Object.entries(group).map(([id, label]) => (
          <button key={id} className={id === key ? 'selected' : ''} onClick={() => setKey(id)}>
            {label}
          </button>
        ))}
        <small>{t('访客', 'Visitors')}</small>
      </header>
      <div>
        {rows === false
          ? t('加载失败', 'Failed to load')
          : rows === null
            ? t('加载中…', 'Loading…')
            : !rows.length
              ? t('暂无数据', 'No data')
              : rows.map(({ x, y, z, country }, i) => {
                  const label = key === 'country' && /^[A-Z]{2}$/.test(x) ? regionNames.of(x) : x;
                  const text = country ? label + ' · ' + country : label;
                  return (
                    <button
                      key={i}
                      className="metric"
                      onClick={() => filter({ [key]: x, ...(country ? { country } : {}) })}
                    >
                      <MetricIcon type={key} value={x} country={country} />
                      <b title={text}>{text}</b>
                      <strong>{y.toLocaleString()}</strong>
                      <span className="metric-percent">{z.toFixed(0)}%</span>
                    </button>
                  );
                })}
      </div>
    </section>
  );
}

const sections = {
  overview: [t('概览', 'Overview'), ChartPie],
  realtime: [t('实时', 'Realtime'), Clock],
  events: [t('事件', 'Events'), Zap],
  sessions: [t('会话', 'Sessions'), User],
};
function Details({ section, rows }) {
  const sessions = section === 'sessions';
  return (
    <div className="panel detail">
      <h2>
        {sections[section][0]}
        {t(' · 最近 100 条', ' · Last 100')}
      </h2>
      {!rows.length
        ? t('暂无数据', 'No data')
        : rows.map((r, i) => (
            <div className="line" key={i}>
              <time>
                {new Date(r.createdAt || r.lastAt).toLocaleString(en ? 'en' : 'zh-CN', {
                  timeZone: zone,
                })}
              </time>
              <strong>
                {sessions
                  ? r.views + t(' 次浏览 · ', ' views · ') + r.events + t(' 次事件', ' events')
                  : r.eventName || t('页面浏览', 'Page view')}
              </strong>
              <div className="detail-icons">
                {!sessions && r.urlPath}
                {['browser', 'os', 'device'].map((type) =>
                  r[type] && (sessions || type !== 'os') ? (
                    <span key={type} title={r[type]}>
                      <MetricIcon type={type} value={r[type]} />
                      {sessions && r[type]}
                    </span>
                  ) : null,
                )}
              </div>
              <div className="detail-icons">
                {(r.country || r.city) && (
                  <span>
                    <MetricIcon type="country" value={r.country} />
                    {[r.country, r.city].filter(Boolean).join(' · ')}
                  </span>
                )}
                {r.referrerDomain && (
                  <span>
                    <MetricIcon type="referrer" value={r.referrerDomain} />
                    {r.referrerDomain}
                  </span>
                )}
              </div>
            </div>
          ))}
    </div>
  );
}

function Dashboard({ sites, setSites, logout, dark, setDark }) {
  const [id, setId] = useState(sites[0]?.id);
  const [section, setSection] = useState('overview');
  const [range, setRange] = useState('24h');
  const [history, setHistory] = useState(null);
  const bounds = history?.id === id ? reportPeriod(range, history.startDate, history.now) : null;
  const custom = typeof range === 'object';
  const [filter, setFilter] = useState({});

  const [revision, refresh] = useState(0);
  const [view, setView] = useState(null);
  const [rankingLoad, setRankingLoad] = useState(null);
  const [error, setError] = useState(false);
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    localStorage.theme = dark ? 'dark' : 'light';
  }, [dark]);
  useEffect(() => {
    const interval = setInterval(
      () => refresh((n) => n + 1),
      section === 'realtime' ? 10000 : (range === 'all' || custom || Number(range) >= 90) ? 900000 : 60000,
    );
    return () => clearInterval(interval);
  }, [section, range]);
  useEffect(() => {
    if (!id || section === 'settings') return;
    const abort = new AbortController();
    async function fetchReports() {
      const { startDate } = section === 'realtime' || (!custom && range !== 'all') ? {} :
        await api('websites/' + id + '/daterange', null, abort.signal);
      if (abort.signal.aborted) return;
      const now = Date.now();
      if (startDate !== undefined) setHistory({ id, startDate, now });
      const { start, end, hour } = reportPeriod(section === 'realtime' ? '1' : range, startDate, now);
      const params = new URLSearchParams({
        startAt: start,
        endAt: end,
        unit: hour ? 'hour' : 'day',
        timezone: zone,
        ...filter,
      });
      function load(route) {
        const [metric, ...rest] = route.split('&');
        return api(
          'websites/' + id + '/' + metric + '?' + [params, ...rest].join('&'),
          null,
          abort.signal,
        );
      }
      // Large reports share one SQLite connection. Queue them before starting
      // HTTP requests so waiting for another report won't consume their timeout.
      const request = end - start >= 90 * 86400000 ? serialReports(load, abort.signal) : load;
      const [active, data, trend] = await Promise.all([
        request('active'),
        ...(section === 'overview' ? [request('stats'), request('pageviews')] : [request(section)]),
      ]);
      if (abort.signal.aborted) return;
      setView({ active, data, trend, section, start, end, hour });
      setRankingLoad(() => section === 'overview' ? request : null);
    }
    setError(false);
    fetchReports()
      .catch((e) => {
        if (!abort.signal.aborted) {
          if (e.message === '401') logout();
          else setError(true);
        }
      });
    return () => abort.abort();
  }, [id, section, range, filter, revision]);
  function change(fn) {
    setView(null);
    setRankingLoad(null);
    fn();
  }
  return (
    <div className="layout">
      <aside>
        <strong className="brand">
          <Logo />
          umami
        </strong>
        <nav>
          {Object.entries(sections).map(([key, [title, Icon]]) => (
            <button
              key={key}
              className={key === section ? 'selected' : ''}
              onClick={() =>
                change(() => {
                  setSection(key);
                  setFilter({});
                })
              }
            >
              <Icon size={17} />
              {title}
            </button>
          ))}
          <button
            className={section === 'settings' ? 'selected' : ''}
            onClick={() => change(() => setSection('settings'))}
          >
            <Gear size={17} />
            {t('设置', 'Settings')}
          </button>
        </nav>
        <footer>
          <button title={t('切换主题', 'Toggle theme')} onClick={() => setDark(!dark)}>
            {dark ? <Sun /> : <Moon />}
          </button>
          <button onClick={logout}>
            <LogOut size={16} />
            {t('退出', 'Sign out')}
          </button>
        </footer>
      </aside>
      {section === 'settings' ? (
        <Settings
          {...{ sites, api, logout, dark, setDark }}
          update={(data) => {
            setSites(data);
            if (!data.some((s) => s.id === id)) {
              setId(data[0]?.id);
              setRange('24h');
              setFilter({});
            }
          }}
        />
      ) : !id ? (
        <main>{t('当前账号没有个人网站', 'No websites. Open Settings to add one.')}</main>
      ) : (
        <main>
          <header>
            <MetricIcon type="hostname" value={sites.find((s) => s.id === id)?.domain} />
            <Select
              className="site-picker"
              triggerProps={{ 'aria-label': t('网站', 'Website') }}
              alignItemWithTrigger={false}
              popoverProps={{ className: 'dashboard-menu' }}
              value={id}
              items={sites.map(site => ({ value: site.id, label: site.name }))}
              onChange={value =>
                change(() => {
                  setId(value);
                  if (custom) setRange('24h');
                  setFilter({});
                })
              }
            />
            <small className="online">
              ● {view?.active.visitors ?? '—'}
              {t(' 人在线', ' online')}
            </small>
            {section === 'realtime' ? (
              <small>{t('过去 30 分钟', 'Last 30 minutes')}</small>
            ) : (
              <Select
                triggerProps={{ 'aria-label': t('时间范围', 'Date range') }}
                alignItemWithTrigger={false}
                popoverProps={{ className: 'dashboard-menu', align: 'end' }}
                value={custom ? 'custom' : range}
                items={[
                  { value: 'all', label: t('全部时间', 'All time') },
                  { value: 'custom', label: t('自定义', 'Custom') },
                  { value: '24h', label: t('最近 24 小时', 'Last 24 hours') },
                  { value: '1', label: t('今天', 'Today') },
                  ...[7, 30, 90, 365].map(n => ({
                    value: String(n),
                    label: t(`最近 ${n} 天`, `Last ${n} days`),
                  })),
                ]}
                onChange={value => change(() => setRange(value === 'custom' ? {} : value))}
              />
            )}
            <button title={t('刷新', 'Refresh')} onClick={() => refresh((n) => n + 1)}>
              <RefreshCw size={16} />
            </button>
          </header>
          {section !== 'realtime' && bounds && (range === 'all' || custom) && (
            <div className="line date-filter">
              <label>
                {t('从', 'From')}
                <input type="date" min={bounds.first} max={bounds.to} value={bounds.from}
                  onChange={e => {
                    const from = e.target.value;
                    if (from && e.target.validity.valid)
                      change(() => setRange({ from, to: bounds.to }));
                  }} />
              </label>
              <label>
                {t('至', 'To')}
                <input type="date" min={bounds.from} max={bounds.today} value={bounds.to}
                  onChange={e => {
                    const to = e.target.value;
                    if (to && e.target.validity.valid)
                      change(() => setRange({ from: bounds.from, to }));
                  }} />
              </label>
            </div>
          )}
          {Object.keys(filter).length > 0 && (
            <button className="selected chip" onClick={() => change(() => setFilter({}))}>
              <MetricIcon
                type={Object.keys(filter)[0]}
                value={Object.values(filter)[0]}
                country={filter.country}
              />
              {Object.values(filter)[0]} ×
            </button>
          )}
          {error ? (
            <p role="alert">
              {t('统计加载失败，请刷新重试。', 'Failed to load analytics. Please refresh.')}
            </p>
          ) : !view ? (
            t('加载中…', 'Loading…')
          ) : view.section === 'overview' ? (
            <>
              <Summary stats={view.data} />
              <Trend {...view} data={view.trend} dark={dark} />
            </>
          ) : (
            <Details section={view.section} rows={view.data} />
          )}
          {!error && rankingLoad && (
            <div style={{ display: view ? undefined : 'none' }} className="panels">
              {groups.map((group, i) => (
                <Ranking
                  key={i}
                  group={group}
                  load={rankingLoad}
                  filter={(v) => change(() => setFilter(v))}
                />
              ))}
            </div>
          )}
        </main>
      )}
    </div>
  );
}
function App() {
  const [dark, setDark] = useState(localStorage.theme === 'dark');
  const [sites, setSites] = useState();
  const check = () =>
    api('websites')
      .then((r) => setSites(r.data))
      .catch(() => setSites(null));
  useEffect(() => {
    check();
  }, []);
  async function logout() {
    try {
      await api('auth/logout', {});
    } finally {
      setSites(null);
    }
  }
  return (
    <ZenProvider theme={dark ? 'dark' : 'light'}>
      {sites === undefined ? null : sites ? (
        <Dashboard
          setSites={setSites}
          dark={dark}
          setDark={setDark}
          sites={sites}
          logout={logout}
        />
      ) : (
        <Login onLogin={check} />
      )}
    </ZenProvider>
  );
}
createRoot(document.getElementById('root')).render(<App />);
