import { useState, useEffect } from 'react';
import { MetricIcon } from './icons';
export const en = localStorage.language === 'en';
export const t = (zh, english) => (en ? english : zh);
document.documentElement.lang = en ? 'en' : 'zh-CN';
export function Settings({ api, sites, update, logout, dark, setDark }) {
  const [me, set] = useState(null),
    [tab, select] = useState('sites'),
    [msg, say] = useState(''),
    [busy, wait] = useState(false);
  const [edit, open] = useState(null);
  const tabs = {
    sites: t('网站管理', 'Websites'),
    account: t('账号设置', 'Account'),
    ...(me?.role === 'admin' ? { users: t('用户管理', 'Users') } : {}),
    system: t('系统设置', 'System'),
  };
  const load = () => api('settings').then(set);
  function error(e) {
    if (e.message === '401') return logout();
    say(
      {
        403: t('当前密码错误或权限不足', 'Incorrect password or insufficient permissions'),
        409: t('用户名已存在', 'Username taken'),
        429: t('尝试过多，请稍后再试', 'Too many attempts. Try later.'),
        400: t('请检查填写内容和密码长度', 'Check the fields and password length'),
      }[e.message] || t('请求失败，请刷新重试', 'Request failed. Please refresh.'),
    );
  }
  useEffect(() => {
    load().catch(error);
  }, []);
  async function save(action, data) {
    wait(true);
    say('');
    try {
      await api('settings/' + action, data);
      if (action === 'account') return logout();
      if (action.includes('site')) update((await api('websites')).data);
      await load();
      open(null);
      say(t('已保存', 'Saved'));
    } catch (e) {
      error(e);
    } finally {
      wait(false);
    }
  }
  const submit = (action, id) => (e) => {
    e.preventDefault();
    const data = Object.fromEntries(new FormData(e.currentTarget));
    if (id) data.id = id;
    if (action === 'retention') {
      data.days = Number(data.days);
      if (
        data.days &&
        !confirm(
          t(
            '将永久删除超期的事件和会话数据，确定启用？',
            'Permanently erase expired analytics data?',
          ),
        )
      )
        return;
    }
    save(action, data);
  };
  const current = (
    <label>
      {t('当前账号密码', 'Your current password')}
      <input type="password" name="current" autoComplete="current-password" required />
    </label>
  );
  const credentials = (
    <>
      <label>
        {t('用户名', 'Username')}
        <input
          name="username"
          maxLength={255}
          required
          defaultValue={tab === 'account' ? me?.username : ''}
        />
      </label>
      <label>
        {tab === 'account'
          ? t('新密码（留空则不修改）', 'New password (optional)')
          : t('初始密码', 'Initial password')}
        <input
          name="password"
          type="password"
          autoComplete="new-password"
          placeholder={t('至少 10 个字符，最多 72 字节', '10 characters minimum, 72 bytes maximum')}
          minLength={10}
          required={tab === 'users'}
        />
      </label>
    </>
  );
  const buttons = (
    <div className="actions">
      <button className="primary" disabled={busy}>
        {t('保存', 'Save')}
      </button>
      {edit && (
        <button type="button" onClick={() => open(null)}>
          {t('取消', 'Cancel')}
        </button>
      )}
    </div>
  );
  const roles = {
    user: t('普通用户', 'User'),
    'view-only': t('只读', 'View only'),
    admin: t('管理员', 'Administrator'),
  };
  const manage = me?.role === 'admin' || me?.role === 'user';
  function code(site) {
    const snippet =
      '<script defer src="' +
      location.origin +
      '/script.js" data-website-id="' +
      site.id +
      '"></script>';
    return (
      <div className="snippet">
        <code>{snippet}</code>
        <button
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(snippet);
              say(t('已复制', 'Copied'));
            } catch {
              say(t('请手动复制代码', 'Select the code to copy it'));
            }
          }}
        >
          {t('复制代码', 'Copy code')}
        </button>
      </div>
    );
  }
  return (
    <main className="settings">
      <h1>{t('设置', 'Settings')}</h1>
      <div className="actions">
        {Object.entries(tabs).map(([id, title]) => (
          <button
            key={id}
            className={tab === id ? 'selected' : ''}
            onClick={() => {
              select(id);
              open(null);
              say('');
            }}
          >
            {title}
          </button>
        ))}
      </div>
      {msg && <strong role="status">{msg}</strong>}
      {me && (
        <section className="panel" key={tab}>
          <div className="actions">
            <h2>{tabs[tab]}</h2>
            {tab === 'sites' && manage && !edit && (
              <button className="primary" onClick={() => open({})}>
                {t('添加网站', 'Add website')}
              </button>
            )}
            {tab === 'users' && !edit && (
              <button className="primary" onClick={() => open({})}>
                {t('添加用户', 'Add user')}
              </button>
            )}
          </div>
          {tab === 'sites' &&
            (edit ? (
              <form onSubmit={submit('site', edit.id)}>
                <label>
                  {t('网站名称', 'Website name')}
                  <input name="name" required maxLength={100} defaultValue={edit.name} />
                </label>
                <label>
                  {t('域名', 'Domain')}
                  <input
                    name="domain"
                    placeholder="example.com"
                    maxLength={500}
                    defaultValue={edit.domain}
                  />
                </label>
                {buttons}
              </form>
            ) : sites.length ? (
              sites.map((s) => (
                <article key={s.id}>
                  <div className="actions">
                    <MetricIcon type="hostname" value={s.domain} />
                    <strong>{s.name}</strong>
                    <small>{s.domain}</small>
                    {manage && (
                      <>
                        <button onClick={() => open(s)}>{t('编辑', 'Edit')}</button>
                        <button
                          className="danger"
                          disabled={busy}
                          onClick={() =>
                            confirm(
                              t(
                                '删除网站并停止采集？历史数据会保留。',
                                'Remove website and stop collection? History will be retained.',
                              ) +
                                ' ' +
                                s.name,
                            ) && save('delete-site', { id: s.id })
                          }
                        >
                          {t('删除', 'Delete')}
                        </button>
                      </>
                    )}
                  </div>
                  <details>
                    <summary>{t('埋点代码', 'Tracking code')}</summary>
                    {code(s)}
                  </details>
                </article>
              ))
            ) : (
              <p>{t('暂无个人网站', 'No personal websites')}</p>
            ))}
          {tab === 'account' && (
            <form onSubmit={submit('account')}>
              {credentials}
              {current}
              <small>{t('保存后请重新登录', 'Sign in again after saving')}</small>
              {buttons}
            </form>
          )}
          {tab === 'users' &&
            (edit ? (
              <form onSubmit={submit(edit.id ? 'role' : 'add-user', edit.id)}>
                {edit.id ? <strong>{edit.username}</strong> : credentials}
                <label>
                  {t('角色', 'Role')}
                  <select name="role" defaultValue={edit.role || 'user'}>
                    {Object.entries(roles).map(([id, label]) => (
                      <option key={id} value={id}>
                        {label}
                      </option>
                    ))}
                  </select>
                </label>
                {current}
                {buttons}
              </form>
            ) : (
              me.users.map((u) => (
                <article className="actions" key={u.id}>
                  <strong>{u.username}</strong>
                  {roles[u.role]}
                  {u.id !== me.id && (
                    <button onClick={() => open(u)}>{t('修改权限', 'Change role')}</button>
                  )}
                </article>
              ))
            ))}
          {tab === 'system' && (
            <>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  const form = new FormData(e.currentTarget);
                  localStorage.language = form.get('lang');
                  localStorage.timezone = form.get('zone');
                  location.reload();
                }}
              >
                <label>
                  {t('语言', 'Language')}
                  <select name="lang" defaultValue={en ? 'en' : 'zh'}>
                    <option value="zh">简体中文</option>
                    <option value="en">English</option>
                  </select>
                </label>
                <label>
                  {t('报表时区', 'Report time zone')}
                  <select name="zone" defaultValue={localStorage.timezone || ''}>
                    <option value="">{t('跟随浏览器', 'Browser default')}</option>
                    {['UTC', ...Intl.supportedValuesOf('timeZone')].map((z) => (
                      <option key={z}>{z}</option>
                    ))}
                  </select>
                </label>
                <label>
                  {t('主题', 'Theme')}
                  <select
                    value={dark ? 'dark' : 'light'}
                    onChange={(e) => setDark(e.target.value === 'dark')}
                  >
                    <option value="light">{t('浅色', 'Light')}</option>
                    <option value="dark">{t('深色', 'Dark')}</option>
                  </select>
                </label>
                <small>{t('偏好保存在当前浏览器', 'Preferences are stored in this browser')}</small>
                {buttons}
              </form>
              {me.role === 'admin' && sites.length > 0 && (
                <article>
                  <h2>{t('数据保留期限', 'Data retention')}</h2>
                  <p>
                    {t(
                      '每小时检查一次，永久删除过期的事件、属性和不再使用的旧会话。',
                      'Hourly cleanup permanently removes expired events, properties and unused old sessions.',
                    )}
                  </p>
                  {sites.map((s) => (
                    <details key={s.id + '-' + me.retention?.[s.id]}>
                      <summary>
                        {s.name} ·{' '}
                        {Number(me.retention?.[s.id])
                          ? me.retention[s.id] + t(' 天', ' days')
                          : t('永久', 'Forever')}
                      </summary>
                      <form onSubmit={submit('retention', s.id)}>
                        <select name="days" defaultValue={me.retention?.[s.id] || 0}>
                          {[0, 90, 180, 365].map((n) => (
                            <option key={n} value={n}>
                              {n ? n + t(' 天', ' days') : t('永久', 'Forever')}
                            </option>
                          ))}
                        </select>
                        {current}
                        {buttons}
                      </form>
                    </details>
                  ))}
                </article>
              )}
            </>
          )}
        </section>
      )}
    </main>
  );
}
