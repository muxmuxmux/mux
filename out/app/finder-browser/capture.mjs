export function finderPage(url) {
    let address;
    try {
        address = new URL(url);
    } catch {
        return null;
    }
    if (address.username || address.password) return null;
    const path = address.pathname.replace(/\/$/, "");
    const { origin } = address;
    if (origin === "https://www.google.com" && path === "/android/find") {
        return { provider: "googlefindhub", origin, path };
    }
    if (origin === "https://www.icloud.com" && path === "/find") {
        return { provider: "applefindmy", origin, path };
    }
    return null;
}

// Chrome runs this function by itself in the isolated world of the active main frame.
export function readFinderSelection(origin, path) {
    if (location.origin !== origin || location.pathname.replace(/\/$/, "") !== path) return null;
    const selection = window.getSelection();
    if (!selection || selection.rangeCount !== 1 || selection.isCollapsed) return null;
    const range = selection.getRangeAt(0);
    const ancestor = range.commonAncestorContainer;
    const element = ancestor.nodeType === 1 ? ancestor : ancestor.parentElement;
    const controls = "form,input,textarea,select,[contenteditable]";
    if (!element || !document.body.contains(element) || element.closest(controls)) return null;
    if (Array.from(element.querySelectorAll(controls)).some(control => range.intersectsNode(control))) return null;
    for (let node = element; node; node = node.parentElement) {
        const style = window.getComputedStyle(node);
        if (style.visibility !== "visible" || style.display === "none" || style.opacity === "0") return null;
    }
    const bounds = Array.from(range.getClientRects()).filter(rect => rect.height > 0 && rect.width > 0);
    if (!bounds.length || !bounds.every(rect => rect.bottom > 0 && rect.right > 0 &&
        rect.top < window.innerHeight && rect.left < window.innerWidth)) return null;
    const text = selection.toString().trim();
    if (!text || text.length > 320 || /[\u0000-\u0008\u000b-\u001f\u007f]/u.test(text)) return null;
    return text;
}

export function finderCapture(provider, text) {
    if (!["googlefindhub", "applefindmy"].includes(provider) || typeof text !== "string" ||
        !text.trim() || text.length > 320 || /[\u0000-\u0008\u000b-\u001f\u007f]/u.test(text)) return null;
    return JSON.stringify({ type: "mux.finder.selection", version: 1, provider, text });
}
