import type Hls from 'hls.js';

let hlsModulePromise: Promise<typeof import('hls.js')> | null = null;

export function loadHls(): Promise<typeof import('hls.js')> {
	if (!hlsModulePromise) {
		hlsModulePromise = import('hls.js');
	}
	return hlsModulePromise;
}

export type HlsInstance = Hls;
