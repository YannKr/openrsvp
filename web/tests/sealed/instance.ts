import { spawn, type ChildProcess } from 'node:child_process';
import { createWriteStream, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { createServer, request, type IncomingHttpHeaders, type Server } from 'node:http';
import { createServer as createTcpServer, type AddressInfo, type Server as TcpServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { BrowserContext } from '@playwright/test';
import type { Source } from './scan.js';

interface Exchange {
	line: string;
	bytes: Buffer;
}

/**
 * A server of its own with everything around it recorded: a proxy in front of
 * it keeps each request and answer as the server saw them, and a mail server
 * keeps what it sends.
 */
export class Instance {
	readonly dir = mkdtempSync(join(tmpdir(), 'openrsvp-sealed-'));
	readonly traffic: Exchange[] = [];
	readonly mail: Buffer[] = [];
	url = '';
	private process?: ChildProcess;
	private proxy?: Server;
	private smtp?: TcpServer;
	private appPort = 0;

	static async start(): Promise<Instance> {
		const instance = new Instance();
		await instance.run();
		return instance;
	}

	private async run() {
		const binary = resolve(process.env.OPENRSVP_BIN ?? '../bin/openrsvp');
		if (!existsSync(binary)) throw new Error(`${binary} is missing: run "make build" first or set OPENRSVP_BIN`);

		this.smtp = createTcpServer((socket) => {
			socket.write('220 test ESMTP\r\n');
			let input: Buffer = Buffer.alloc(0);
			let inMessage = false;
			socket.on('error', () => {});
			socket.on('data', (chunk: Buffer) => {
				input = Buffer.concat([input, chunk]);
				for (;;) {
					const end = input.indexOf(inMessage ? '\r\n.\r\n' : '\r\n');
					if (end < 0) return;
					const part = input.subarray(0, end);
					input = input.subarray(end + (inMessage ? 5 : 2));
					if (inMessage) {
						this.mail.push(part);
						inMessage = false;
						socket.write('250 OK\r\n');
						continue;
					}
					const command = part.toString().toUpperCase();
					this.mail.push(part);
					if (command.startsWith('DATA')) {
						inMessage = true;
						socket.write('354 go\r\n');
					} else if (command.startsWith('QUIT')) {
						socket.end('221 bye\r\n');
					} else socket.write('250 OK\r\n');
				}
			});
		});
		const smtpPort = await listen(this.smtp);

		this.proxy = createServer((req, res) => {
			const body: Buffer[] = [];
			req.on('data', (part) => body.push(part));
			req.on('end', () => {
				// Without this the answers would be compressed, and nothing in them found.
				delete req.headers['accept-encoding'];
				const forward = request(
					{ port: this.appPort, host: '127.0.0.1', method: req.method, path: req.url, headers: req.headers },
					(answer) => {
						const parts: Buffer[] = [];
						answer.on('data', (part) => parts.push(part));
						answer.on('end', () => {
							const line = `${req.method} ${req.url} ${answer.statusCode}`;
							// The files of the app are the same for everybody.
							if (!req.url!.startsWith('/_app/') && !req.url!.startsWith('/fonts/')) {
								this.traffic.push({
									line,
									bytes: Buffer.concat([Buffer.from(`${line}\n${headerText(req.headers)}\n`), ...body, Buffer.from(`\n${headerText(answer.headers)}\n`), ...parts])
								});
							}
							res.writeHead(answer.statusCode!, answer.headers);
							res.end(Buffer.concat(parts));
						});
					}
				);
				forward.on('error', () => res.destroy());
				forward.end(Buffer.concat(body));
			});
		});
		const proxyPort = await listen(this.proxy);
		this.url = `http://localhost:${proxyPort}`;

		const probe = createTcpServer();
		this.appPort = await listen(probe);
		await new Promise((done) => probe.close(done));

		mkdirSync(join(this.dir, 'uploads'));
		const log = createWriteStream(join(this.dir, 'server.log'));
		this.process = spawn(binary, {
			env: {
				PATH: process.env.PATH,
				ENV: 'development',
				PORT: String(this.appPort),
				BASE_URL: this.url,
				DB_DSN: join(this.dir, 'openrsvp.db'),
				UPLOADS_DIR: join(this.dir, 'uploads'),
				SMTP_HOST: '127.0.0.1',
				SMTP_PORT: String(smtpPort),
				SMTP_FROM: 'party@example.com'
			}
		});
		this.process.stdout!.pipe(log);
		this.process.stderr!.pipe(log);
		await this.until(async () => (await fetch(`http://127.0.0.1:${this.appPort}/health`)).ok);
	}

	/** Waits until check returns something. */
	async until<T>(check: () => T | Promise<T>): Promise<NonNullable<T>> {
		for (let i = 0; ; i++) {
			try {
				const result = await check();
				if (result) return result;
			} catch (err) {
				if (i >= 100) throw err;
			}
			if (i >= 100) throw new Error(`gave up waiting for ${check}`);
			await new Promise((done) => setTimeout(done, 100));
		}
	}

	log(): string {
		return readFileSync(join(this.dir, 'server.log'), 'utf8');
	}

	private readonly sessions = new Map<string, Promise<string>>();

	/** Returns the session of an organizer, who signs in the first time. */
	signIn(email: string): Promise<string> {
		if (!this.sessions.has(email)) this.sessions.set(email, this.openSession(email));
		return this.sessions.get(email)!;
	}

	/** Signs in with a link from the log. */
	private async openSession(email: string): Promise<string> {
		const headers = { 'Content-Type': 'application/json' };
		await fetch(`${this.url}/api/v1/auth/magic-link`, { method: 'POST', headers, body: JSON.stringify({ email }) });
		const token = await this.until(() => {
			const line = this.log().split('\n').findLast((l) => l.includes('magic link generated') && l.includes(email));
			// The log has colours.
			return line?.replace(/\x1b\[\d*m/g, '').match(/token=([a-f0-9]{64})/)?.[1];
		});
		const res = await fetch(`${this.url}/api/v1/auth/verify`, { method: 'POST', headers, body: JSON.stringify({ token }) });
		const cookie = res.headers.getSetCookie().find((c) => c.startsWith('session='))!;
		return cookie.split(';')[0].slice('session='.length);
	}

	async signInBrowser(context: BrowserContext, email: string) {
		await context.addCookies([{ name: 'session', value: await this.signIn(email), url: this.url, httpOnly: true, sameSite: 'Lax' }]);
	}

	/** Calls the API as the browser would, through the recording proxy. */
	async api<T = Record<string, unknown>>(method: string, path: string, body?: unknown, session?: string, headers: Record<string, string> = {}): Promise<T> {
		const res = await fetch(`${this.url}/api/v1${path}`, {
			method,
			headers: { 'Content-Type': 'application/json', Cookie: 'csrf_token=t', 'X-CSRF-Token': 't', ...(session && { Authorization: `Bearer ${session}` }), ...headers },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
		const text = await res.text();
		if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text}`);
		return (text ? (JSON.parse(text).data ?? JSON.parse(text)) : undefined) as T;
	}

	/** Runs a statement on the database file, as somebody with access to the server could. */
	sql(query: string, ...params: (string | number)[]): Record<string, string | number>[] {
		const db = new DatabaseSync(join(this.dir, 'openrsvp.db'));
		try {
			db.exec('PRAGMA busy_timeout = 5000');
			return db.prepare(query).all(...params) as Record<string, string | number>[];
		} finally {
			db.close();
		}
	}

	/** Everything that the server stored, logged, sent or received so far. */
	sources(): Source[] {
		const out: Source[] = [];
		for (const entry of readdirSync(this.dir, { recursive: true, withFileTypes: true })) {
			if (!entry.isFile()) continue;
			const path = join(entry.parentPath, entry.name);
			const kind = entry.name === 'server.log' ? 'log' : path.includes('/uploads/') ? 'uploads' : 'database';
			out.push({ kind, name: entry.name, data: readFileSync(path) });
		}
		for (const { line, bytes } of this.traffic) out.push({ kind: 'traffic', name: line, data: bytes });
		this.mail.forEach((data, i) => out.push({ kind: 'mail', name: `mail part ${i}`, data }));
		// Webhooks cannot reach this machine, but the server keeps what it would send.
		for (const row of this.sql('SELECT id, payload FROM webhook_deliveries')) {
			out.push({ kind: 'webhooks', name: String(row.id), data: Buffer.from(String(row.payload)) });
		}
		return out;
	}

	async stop() {
		if (this.process && this.process.exitCode === null) {
			const gone = new Promise((done) => this.process!.once('exit', done));
			this.process.kill('SIGTERM');
			await gone;
		}
		this.proxy?.closeAllConnections();
		this.proxy?.close();
		this.smtp?.close();
	}

	remove() {
		rmSync(this.dir, { recursive: true, force: true });
	}
}

function headerText(headers: IncomingHttpHeaders): string {
	return Object.entries(headers)
		.map(([name, value]) => `${name}: ${value}`)
		.join('\n');
}

function listen(server: { listen: TcpServer['listen']; address: TcpServer['address'] }): Promise<number> {
	return new Promise((done) => server.listen(0, '127.0.0.1', () => done((server.address() as AddressInfo).port)));
}
