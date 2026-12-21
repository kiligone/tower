/*
 * LuCI compatibility shim for the standalone tower console.
 *
 * The four console pages are the unmodified LuCI sources. They expect LuCI's
 * module loader plus eight globals (E, _, L, ui, view, rpc, baseclass and
 * String.prototype.format). This file provides exactly that surface on top of
 * the console's JSON API, so the pages never need to be forked.
 */
'use strict';

(function (global) {
	/* ── String.prototype.format ─────────────────────────────────────────── */

	if (!String.prototype.format) {
		String.prototype.format = function () {
			var args = Array.prototype.slice.call(arguments);
			var next = 0;
			/* The type character belongs to the placeholder, so the positional
			 * alternative has to consume it too or it leaks into the output. */
			return String(this).replace(/%\[(\d+)\][sd]|%[sd]/g, function (match, index) {
				if (index !== undefined)
					return index in args ? String(args[+index]) : match;
				return next < args.length ? String(args[next++]) : match;
			});
		};
	}

	/* ── Authentication ──────────────────────────────────────────────────── */

	var TOKEN_KEY = 'tower-console-token';
	var unauthorizedHandlers = [];

	var auth = {
		get: function () {
			try { return global.sessionStorage.getItem(TOKEN_KEY) || ''; }
			catch (e) { return ''; }
		},
		set: function (token) {
			try { global.sessionStorage.setItem(TOKEN_KEY, token); }
			catch (e) { /* private mode: the token lives for this page only */ }
		},
		clear: function () {
			try { global.sessionStorage.removeItem(TOKEN_KEY); }
			catch (e) { /* ignore */ }
		},
		onUnauthorized: function (fn) { unauthorizedHandlers.push(fn); },
		notifyUnauthorized: function () {
			auth.clear();
			unauthorizedHandlers.forEach(function (fn) {
				try { fn(); } catch (e) { /* never let a handler break the caller */ }
			});
		}
	};

	/* ── Transport ───────────────────────────────────────────────────────── */

	function readEnvelope(res) {
		return res.text().then(function (text) {
			var parsed = null;
			try { parsed = text ? JSON.parse(text) : null; }
			catch (e) { parsed = null; }

			if (!res.ok)
				return { error: (parsed && parsed.error) || ('HTTP ' + res.status) };
			if (parsed === null)
				return { error: 'bad tower output' };
			return parsed;
		});
	}

	function request(url, body) {
		var headers = { 'Content-Type': 'application/json' };
		var token = auth.get();
		if (token)
			headers['Authorization'] = 'Bearer ' + token;

		return global.fetch(url, {
			method: 'POST',
			headers: headers,
			credentials: 'same-origin',
			body: JSON.stringify(body || {})
		}).then(function (res) {
			return res.text().then(function (text) {
				var parsed = null;
				try { parsed = text ? JSON.parse(text) : null; }
				catch (e) { parsed = null; }

				if (res.status === 401) {
					auth.notifyUnauthorized();
					throw new Error('登录已失效，请重新登录');
				}
				if (!res.ok)
					return { error: (parsed && parsed.error) || ('HTTP ' + res.status) };
				if (parsed === null)
					return { error: 'bad tower output' };
				return parsed;
			});
		});
	}

	/**
	 * Exchanges the account password for a session token.
	 *
	 * This deliberately does not go through request(): a rejected password
	 * returns 401, and the global unauthorized handler would tear the login
	 * form down and swallow the message the operator needs to see.
	 */
	function login(username, password) {
		return global.fetch('/api/v1/auth', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'same-origin',
			body: JSON.stringify({ username: username, password: password })
		}).then(readEnvelope).then(function (res) {
			if (res.error)
				return res;
			if (!res.data || !res.data.token)
				return { error: 'bad tower output' };
			auth.set(res.data.token);
			return { username: res.data.username, expires_at: res.data.expires_at };
		});
	}

	/** Drops the server-side session, then the local token. */
	function logout() {
		return request('/api/v1/logout', {}).catch(function () {
			/* the session is gone either way */
		}).then(function () {
			auth.clear();
		});
	}

	/* ── rpc ─────────────────────────────────────────────────────────────── */

	var rpc = {
		declare: function (spec) {
			var params = spec.params || [];
			return function () {
				var args = Array.prototype.slice.call(arguments);
				var body = {};
				params.forEach(function (name, i) { body[name] = args[i]; });
				return request('/api/v1/' + spec.method, body);
			};
		}
	};

	/* ── E() ─────────────────────────────────────────────────────────────── */

	function appendChildren(el, children) {
		if (children === null || children === undefined || children === false)
			return;
		if (Array.isArray(children)) {
			children.forEach(function (child) { appendChildren(el, child); });
			return;
		}
		if (children instanceof Node) {
			el.appendChild(children);
			return;
		}
		el.appendChild(document.createTextNode(String(children)));
	}

	function isAttrObject(value) {
		return value !== null && typeof value === 'object' &&
			!(value instanceof Node) && !Array.isArray(value);
	}

	function applyAttrs(el, attrs) {
		Object.keys(attrs).forEach(function (key) {
			var value = attrs[key];
			if (value === null || value === undefined || value === false)
				return;

			/* LuCI passes handlers as plain attributes named after the event. */
			if (typeof value === 'function') {
				el.addEventListener(key === 'click' ? 'click' : key.replace(/^on/, ''), value);
				return;
			}
			if (key === 'style' && typeof value === 'object') {
				Object.assign(el.style, value);
				return;
			}
			/* The property must move too, or a prefilled field reads back empty. */
			if (key === 'value' && 'value' in el) {
				el.value = value;
				el.setAttribute('value', String(value));
				return;
			}
			el.setAttribute(key, value === true ? '' : String(value));
		});
	}

	/**
	 * E(tag, attrs, children) — also accepts E(tag, children).
	 *
	 * Pages call both forms: E('p', [ text ]) passes children in the second
	 * slot, so a non-attribute second argument is treated as content.
	 */
	function E(tag, attrs, children) {
		var el = document.createElement(tag);
		if (isAttrObject(attrs)) {
			applyAttrs(el, attrs);
			appendChildren(el, children);
		} else {
			appendChildren(el, attrs);
			appendChildren(el, children);
		}
		return el;
	}

	/* ── ui ──────────────────────────────────────────────────────────────── */

	var toastHost = null;
	var modalHost = null;

	function ensureHost(id, className) {
		var host = document.getElementById(id);
		if (!host) {
			host = E('div', { 'id': id, 'class': className });
			document.body.appendChild(host);
		}
		return host;
	}

	function toast(content, level) {
		toastHost = ensureHost('tower-toasts', 'tower-toasts');
		var node = E('div', { 'class': 'tower-toast tower-toast-' + (level || 'info') });
		appendChildren(node, content);
		toastHost.appendChild(node);
		global.setTimeout(function () {
			node.classList.add('tower-toast-out');
			global.setTimeout(function () {
				if (node.parentNode)
					node.parentNode.removeChild(node);
			}, 250);
		}, level === 'error' ? 6000 : 3200);
	}

	var ui = {
		addNotification: function (title, content, level) {
			toast(content, level);
		},

		showModal: function (title, content) {
			ui.hideModal();
			modalHost = E('div', { 'class': 'tower-modal-backdrop' }, [
				E('div', { 'class': 'tower-modal', 'role': 'dialog', 'aria-modal': 'true' }, [
					E('h3', { 'class': 'tower-modal-title' }, [ title || '' ]),
					E('div', { 'class': 'tower-modal-body' }, [ content ])
				])
			]);
			modalHost.addEventListener('click', function (ev) {
				if (ev.target === modalHost)
					ui.hideModal();
			});
			document.body.appendChild(modalHost);
		},

		hideModal: function () {
			if (modalHost && modalHost.parentNode)
				modalHost.parentNode.removeChild(modalHost);
			modalHost = null;
		},

		/**
		 * Wraps a handler the way LuCI does: the control is disabled while the
		 * returned promise is pending, so a double click cannot fire two
		 * exports, and a rejection becomes a visible error instead of a
		 * silently swallowed one.
		 */
		createHandlerFn: function (ctx, fn) {
			return function (ev) {
				var el = ev && ev.currentTarget;
				var result;
				try { result = fn.call(ctx, ev); }
				catch (e) { toast(String((e && e.message) || e), 'error'); return; }

				if (!result || typeof result.then !== 'function')
					return;

				if (el)
					el.disabled = true;
				result.catch(function (e) {
					toast(String((e && e.message) || e), 'error');
				}).then(function () {
					if (el)
						el.disabled = false;
				});
			};
		}
	};

	/* ── L ───────────────────────────────────────────────────────────────── */

	var ROUTE_PREFIX = 'admin/services/tower';

	var L = {
		resolveDefault: function (promise, fallback) {
			return Promise.resolve(promise).then(function (value) {
				return (value === null || value === undefined) ? fallback : value;
			}, function () {
				return fallback;
			});
		},

		/* LuCI menu paths become console routes: .../tower/nodes -> /nodes */
		url: function (path) {
			var route = String(path || '').replace(ROUTE_PREFIX, '').replace(/\/+$/, '');
			return route === '' ? '/' : route;
		},

		resource: function (path) {
			return '/static/' + String(path || '').replace(/^\/+/, '');
		}
	};

	/* ── Module loading ──────────────────────────────────────────────────── */

	/**
	 * Evaluates a LuCI source file.
	 *
	 * Each page ends with a top-level `return`, which is a syntax error in a
	 * plain script, so the source becomes a function body and the globals it
	 * needs are passed in as parameters. The 'require x' lines are inert string
	 * statements here and can stay.
	 */
	function loadModule(url, deps) {
		return global.fetch(url, { cache: 'no-store', credentials: 'same-origin' })
			.then(function (res) {
				if (!res.ok)
					throw new Error('加载 ' + url + ' 失败：HTTP ' + res.status);
				return res.text();
			})
			.then(function (source) {
				var names = Object.keys(deps);
				var factory = new Function(names.join(','), source);
				return factory.apply(null, names.map(function (name) { return deps[name]; }));
			});
	}

	/* ── baseclass / view / _ ────────────────────────────────────────────── */

	/* Both are used as plain singletons here, so extend is the identity. */
	var baseclass = { extend: function (proto) { return proto; } };
	var view = { extend: function (proto) { return proto; } };

	/* The pages are already Simplified Chinese; _() marks translatable text. */
	function _(text) { return text; }

	global.TowerShim = {
		E: E,
		L: L,
		ui: ui,
		rpc: rpc,
		view: view,
		baseclass: baseclass,
		_: _,
		auth: auth,
		login: login,
		logout: logout,
		request: request,
		loadModule: loadModule,
		toast: toast
	};
})(window);
