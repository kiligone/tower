/*
 * Console shell: token gate, navigation and page rendering.
 *
 * The pages themselves come from the LuCI sources and are loaded as modules
 * through the shim. This file only decides which one to show and gives it the
 * globals it expects.
 */
'use strict';

(function () {
	var shim = window.TowerShim;
	var E = shim.E;
	var ui = shim.ui;
	var auth = shim.auth;

	var PAGES = [
		{ id: 'subscriptions', title: '订阅', file: '/static/view/tower/subscriptions.js' },
		{ id: 'nodes', title: '节点', file: '/static/view/tower/nodes.js' },
		{ id: 'rules', title: '规则', file: '/static/view/tower/rules.js' },
		{ id: 'export', title: '导出', file: '/static/view/tower/export.js' }
	];

	var appEl = document.getElementById('tower-app');
	var towerPromise = null;

	function clear(el) {
		while (el.firstChild)
			el.removeChild(el.firstChild);
	}

	function append(el, content) {
		if (content === null || content === undefined || content === false)
			return;
		if (Array.isArray(content)) {
			content.forEach(function (child) { append(el, child); });
			return;
		}
		if (content instanceof Node) {
			el.appendChild(content);
			return;
		}
		el.appendChild(document.createTextNode(String(content)));
	}

	function pageById(id) {
		for (var i = 0; i < PAGES.length; i++)
			if (PAGES[i].id === id)
				return PAGES[i];
		return null;
	}

	function routeFromLocation() {
		var path = window.location.pathname.replace(/^\/+/, '').replace(/\/+$/, '');
		return pageById(path) ? path : 'subscriptions';
	}

	/* ── tower.js is shared by every page, so it is loaded once ───────────── */

	function loadTower() {
		if (!towerPromise) {
			towerPromise = shim.loadModule('/static/tower.js', {
				baseclass: shim.baseclass,
				rpc: shim.rpc,
				E: shim.E,
				_: shim._,
				L: shim.L
			});
		}
		return towerPromise;
	}

	/* ── Rendering ───────────────────────────────────────────────────────── */

	var viewEl = null;

	function renderPage(id) {
		var page = pageById(id) || PAGES[0];
		setActive(page.id);

		clear(viewEl);
		viewEl.appendChild(E('div', { 'class': 'tower-status' }, [ '加载中…' ]));

		return loadTower().then(function (tower) {
			return shim.loadModule(page.file, {
				view: shim.view,
				ui: shim.ui,
				tower: tower,
				E: shim.E,
				_: shim._,
				L: shim.L
			});
		}).then(function (proto) {
			return Promise.resolve(proto.load ? proto.load() : null)
				.then(function (data) { return proto.render(data); });
		}).then(function (node) {
			clear(viewEl);
			append(viewEl, node);
		}).catch(function (err) {
			clear(viewEl);
			viewEl.appendChild(E('div', { 'class': 'tower-status tower-status-error' }, [
				E('p', {}, [ '页面加载失败：' + String((err && err.message) || err) ]),
				E('button', {
					'class': 'btn cbi-button',
					'click': function () { renderPage(page.id); }
				}, [ '重试' ])
			]));
		});
	}

	/* ── Navigation ──────────────────────────────────────────────────────── */

	var navLinks = {};

	function setActive(id) {
		Object.keys(navLinks).forEach(function (key) {
			navLinks[key].classList.toggle('tower-nav-active', key === id);
		});
	}

	function navigate(id, push) {
		var url = id === 'subscriptions' ? '/' : '/' + id;
		if (push !== false && window.location.pathname !== url)
			window.history.pushState({ page: id }, '', url);
		renderPage(id);
	}

	function buildConsole() {
		clear(appEl);

		var nav = E('nav', { 'class': 'tower-nav' });
		PAGES.forEach(function (page) {
			var link = E('a', {
				'class': 'tower-nav-link',
				'href': page.id === 'subscriptions' ? '/' : '/' + page.id
			}, [ page.title ]);
			link.addEventListener('click', function (ev) {
				ev.preventDefault();
				navigate(page.id);
			});
			navLinks[page.id] = link;
			nav.appendChild(link);
		});

		nav.appendChild(E('span', { 'class': 'tower-nav-spacer' }));
		nav.appendChild(E('button', {
			'class': 'btn cbi-button tower-nav-logout',
			'click': function () {
				/* Revoke server-side too, so a copied token stops working. */
				shim.logout().then(showLogin);
			}
		}, [ '退出' ]));

		viewEl = E('main', { 'class': 'tower-view' });
		appEl.appendChild(nav);
		appEl.appendChild(viewEl);
	}

	/* ── Login ───────────────────────────────────────────────────────────── */

	function showLogin() {
		clear(appEl);

		var userInput = E('input', {
			'class': 'cbi-input-text tower-login-input',
			'type': 'text',
			'placeholder': '用户名',
			'autocomplete': 'username',
			'spellcheck': 'false',
			'autofocus': 'autofocus'
		});
		var passInput = E('input', {
			'class': 'cbi-input-text tower-login-input',
			'type': 'password',
			'placeholder': '密码',
			'autocomplete': 'current-password'
		});
		var status = E('p', { 'class': 'tower-login-status' });
		var button = E('button', {
			'class': 'btn cbi-button cbi-button-apply tower-login-button',
			'click': function () { submit(); }
		}, [ '进入控制台' ]);

		function fail(message) {
			status.textContent = message;
			status.className = 'tower-login-status tower-login-error';
			button.disabled = false;
		}

		function submit() {
			var username = userInput.value.trim();
			var password = passInput.value;
			if (!username || !password) {
				fail('请输入用户名和密码');
				return;
			}
			status.textContent = '验证中…';
			status.className = 'tower-login-status';
			button.disabled = true;

			shim.login(username, password).then(function (res) {
				if (res && res.error) {
					fail(res.error);
					/* A wrong password must not carry into the next attempt. */
					passInput.value = '';
					return;
				}
				showConsole();
			}).catch(function (err) {
				fail(String((err && err.message) || err));
			});
		}

		[ userInput, passInput ].forEach(function (el) {
			el.addEventListener('keydown', function (ev) {
				if (ev.key === 'Enter')
					submit();
			});
		});

		appEl.appendChild(E('div', { 'class': 'tower-login' }, [
			E('h1', { 'class': 'tower-login-title' }, [ 'Tower' ]),
			E('p', { 'class': 'tower-login-hint' }, [
				'默认账号 ', E('code', {}, [ 'admin' ]), ' / ', E('code', {}, [ 'password' ]),
				E('br'),
				'可在 ', E('code', {}, [ '/etc/tower/web-auth.json' ]), ' 中修改'
			]),
			E('label', { 'class': 'tower-login-label' }, [ '用户名' ]),
			userInput,
			E('label', { 'class': 'tower-login-label' }, [ '密码' ]),
			passInput,
			status,
			button
		]));
	}

	function showConsole() {
		buildConsole();
		renderPage(routeFromLocation());
	}

	/* ── Boot ────────────────────────────────────────────────────────────── */

	window.addEventListener('popstate', function () {
		if (viewEl)
			renderPage(routeFromLocation());
	});

	/* A rejected token anywhere drops the console back to the login gate. */
	auth.onUnauthorized(function () {
		showLogin();
		shim.toast('令牌已失效，请重新登录', 'error');
	});

	if (auth.get())
		showConsole();
	else
		showLogin();
})();
