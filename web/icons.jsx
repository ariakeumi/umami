import { CircleHelp, Globe } from 'lucide-react';
import { useState } from 'react';
import { FAVICON_URL } from '@/lib/constants';

// The Go user-agent parser and historical Umami sessions use different names.
const aliases = {
  os: {
    macos: 'mac-os',
    'mac-os-x': 'mac-os',
    android: 'android-os',
    chromeos: 'chrome-os',
    windows: 'windows-10',
    'windows-nt': 'windows-10',
    'windows-phone': 'windows-mobile',
    blackberry: 'blackberry-os',
  },
  browser: {
    'ios-(webview)': 'ios-webview',
    'chrome-(webview)': 'chromium-webview',
    'miui-browser': 'miui',
    yandex: 'yandexbrowser',
    'mobile-safari': 'safari',
    'internet-explorer': 'ie',
    'samsung-browser': 'samsung',
    'headless-chrome': 'chrome',
    'facebook-app': 'facebook',
    'instagram-app': 'instagram',
  },
};
const icons = new Set(ICON_PATHS);

function favicon(value) {
  try {
    const { hostname } = new URL(value.includes('://') ? value : 'https://' + value);
    if (/^[a-z0-9.-]+\.[a-z]{2,}$/.test(hostname) && !hostname.endsWith('.local')) {
      return FAVICON_URL.replace('{{domain}}', hostname);
    }
  } catch {
    // Invalid or incomplete domains use the globe.
  }
}

export function MetricIcon({ type, value, country }) {
  const [failed, setFailed] = useState(null);
  if (type === 'region' || type === 'city') {
    type = 'country';
    value = country;
  }
  const remote = type === 'referrer' || type === 'hostname';
  let src;
  if (remote) {
    src = value && favicon(value);
  } else if (['browser', 'os', 'device', 'country'].includes(type)) {
    const key = value?.toLowerCase().replace(/[ ./]/g, '-');
    const path = type + '/' + (aliases[type]?.[key] || key) + '.png';
    if (key && key !== 'unknown' && icons.has(path)) src = '/images/' + path;
  } else {
    return null;
  }
  if (!src || failed === src) {
    const Icon = remote ? Globe : CircleHelp;
    return <Icon size={16} aria-hidden="true" />;
  }
  return (
    <img
      className="metric-icon"
      src={src}
      alt=""
      width={type === 'country' ? 20 : 16}
      height={16}
      loading="lazy"
      referrerPolicy="no-referrer"
      onError={() => setFailed(src)}
    />
  );
}
