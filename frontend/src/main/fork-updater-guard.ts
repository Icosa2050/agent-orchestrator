// Fork: updater seam (FORK.md, sync 2026-12-07 pass 2). electron-updater builds
// its platform updater (MacUpdater, ...) the first time its `autoUpdater` export
// is read, and that constructor throws for a version that is not semver. Read at
// module load, that threw out of Electron main and showed a crash dialog. The
// fork resolves the updater lazily: under LOCAL_DISTRIBUTION it is never built,
// and anywhere else a construction error is logged once and the app carries on
// with an inert updater that never touches the network.
import { EventEmitter } from "node:events";
import { AoError } from "../../../packages/shared/telemetry/ao-error";

export type UpdaterAvailability = "available" | "disabled" | "failed";

export interface GuardedUpdater<T extends object> {
	/** Stands in for the real updater; every access resolves it lazily. */
	readonly updater: T;
	/** "disabled" (local build), "failed" (construction threw) or "available". */
	availability(): UpdaterAvailability;
}

/** Same surface auto-updater.ts touches, doing nothing and fetching nothing. */
export function createInertUpdater(): object {
	const unavailable = () => Promise.reject(new AoError("UPDATER_UNAVAILABLE", "the updater is not available in this build"));
	return Object.assign(new EventEmitter(), {
		autoDownload: false,
		autoInstallOnAppQuit: false,
		allowPrerelease: false,
		allowDowngrade: false,
		disableDifferentialDownload: true,
		channel: null as string | null,
		logger: null as unknown,
		downloadedUpdateHelper: null,
		httpExecutor: { request: unavailable },
		setFeedURL: () => undefined,
		checkForUpdates: () => Promise.resolve(null),
		downloadUpdate: unavailable,
		quitAndInstall: () => undefined,
	});
}

export function guardUpdater<T extends object>(
	construct: () => T,
	options: { disabled: boolean; log?: (message: string, error: unknown) => void },
): GuardedUpdater<T> {
	let state: UpdaterAvailability | "pending" = options.disabled ? "disabled" : "pending";
	let target: object | null = null;
	const resolve = (): object => {
		if (target) return target;
		if (state === "pending") {
			try {
				target = construct();
				state = "available";
				return target;
			} catch (error) {
				state = "failed";
				(options.log ?? ((message, err) => console.error(message, err)))(
					"[auto-updater] updater unavailable; continuing without updates:",
					error,
				);
			}
		}
		target = createInertUpdater();
		return target;
	};
	const updater = new Proxy({} as T, {
		get(_shell, prop) {
			const real = resolve();
			const value = Reflect.get(real, prop, real);
			return typeof value === "function" ? value.bind(real) : value;
		},
		set(_shell, prop, value) {
			return Reflect.set(resolve(), prop, value);
		},
		has(_shell, prop) {
			return Reflect.has(resolve(), prop);
		},
	});
	return {
		updater,
		availability: () => {
			if (state === "pending") resolve();
			return state as UpdaterAvailability;
		},
	};
}
