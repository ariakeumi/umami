package main

import "strings"

// Normalize both stored session names and bound filters. Legacy detect-browser
// IDs and Lite's user agent parser can describe the same browser differently.
func browserSQL(expr string) string {
	return strings.ReplaceAll(`case lower(trim(@name))
 when 'crios' then 'Chrome'
 when 'chrome (ios)' then 'Chrome'
 when 'fxios' then 'Firefox'
 when 'firefox (ios)' then 'Firefox'
 when 'edge-chromium' then 'Edge'
 when 'edge-ios' then 'Edge'
 when 'edge (chromium)' then 'Edge'
 when 'edge (ios)' then 'Edge'
 when 'microsoft edge' then 'Edge'
 when 'ios' then 'Safari'
 when 'mobile safari' then 'Safari'
 when 'chromium-webview' then 'Chrome (webview)'
 when 'chrome (webview)' then 'Chrome (webview)'
 when 'ios-webview' then 'iOS (webview)'
 when 'ios (webview)' then 'iOS (webview)'
 when 'ie' then 'Internet Explorer'
 when 'msie' then 'Internet Explorer'
 when 'pie' then 'Pocket IE'
 when 'pocket ie' then 'Pocket IE'
 when 'samsung' then 'Samsung Browser'
 when 'samsung internet' then 'Samsung Browser'
 when 'opera-mini' then 'Opera Mini'
 when 'android' then 'Android Browser'
 when 'miui' then 'MIUI Browser'
 when 'miui browser' then 'MIUI Browser'
 when 'yandexbrowser' then 'Yandex'
 when 'yandex browser' then 'Yandex'
 when 'facebook' then 'Facebook App'
 when 'instagram' then 'Instagram App'
 when 'tiktok app' then 'TikTok App'
 when 'aol' then 'AOL'
 when 'bb10' then 'BlackBerry 10'
 when 'blackberry 10' then 'BlackBerry 10'
 when 'blackberry' then 'BlackBerry'
 when 'kakaotalk' then 'KakaoTalk'
 when 'netfront' then 'NetFront'
 when 'phantomjs' then 'PhantomJS'
 when 'uc browser' then 'UC Browser'
 when 'qq browser' then 'QQ Browser'
 else initcap(trim(@name)) end`, "@name", expr)
}
