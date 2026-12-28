import { useCallback, useEffect, useRef } from "react";

type BlurSource = { addListener: (event: "blur", listener: () => void) => () => void };

/** Starts a request whose result counts only until a newer one starts, the screen blurs, the key changes, or it unmounts. */
export function useFocusedRequest(key: string, navigation: BlurSource): () => () => boolean {
	const latest = useRef(0);
	useEffect(() => {
		const unsubscribe = navigation.addListener("blur", () => { latest.current++; });
		return () => {
			unsubscribe();
			// oxlint-disable-next-line react-hooks/exhaustive-deps -- Fork: upstream code from sync 2026-12-28, kept as upstream wrote it
			latest.current++;
		};
	}, [key, navigation]);
	return useCallback(() => {
		const request = ++latest.current;
		return () => request === latest.current;
	}, []);
}
