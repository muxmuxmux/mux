package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

@Serializable
internal data class BrowserTarget(val name: String, val kind: String, val url: String = "", val newTab: Boolean = false)

@Serializable
internal data class BrowserDocument(val url: String, val title: String, val text: String, val targets: List<BrowserTarget>)

private val browserDocumentJson = Json { ignoreUnknownKeys = true }

internal fun decodeBrowserDocument(raw: String?): BrowserDocument? {
    if (raw == null || raw.length > 56_000) return null
    val doc = runCatching { browserDocumentJson.decodeFromString<BrowserDocument>(raw) }.getOrNull() ?: return null
    if (browserOrigin(doc.url) == null) return null
    return doc.copy(title = doc.title.take(160), text = doc.text.take(6_000), targets = doc.targets.take(20)
        .map { it.copy(name = it.name.take(160)) })
}

internal fun BrowserTarget.available(): Boolean = name.isNotBlank() && when (kind) {
    "link" -> browserAddress(url) != null
    "disclosure", "menu" -> url.isEmpty() && !newTab
    else -> false
}

// Only fixed app code calls these scripts. The same probe enumerates controls for reading and
// activation so an element must still match the exact visible document and control snapshot.
private val BrowserProbe = """
    function probe() {
      if (!document.body || document.querySelector('input[type="password"], input[autocomplete="one-time-code"]')) return null;
      const clean = (s, max) => s.replace(/\s+/g, ' ').trim().slice(0, max);
      const visible = (box, el) => {
        if (!(box.width > 0 && box.height > 0 && box.left >= 0 && box.top >= 0 &&
              box.right <= window.innerWidth && box.bottom <= window.innerHeight)) return false;
        for (let parent = el; parent && parent !== document.body; parent = parent.parentElement) {
          const style = getComputedStyle(parent);
          if (/(hidden|clip|scroll|auto)/.test(style.overflowX + ' ' + style.overflowY)) {
            const clip = parent.getBoundingClientRect();
            if (box.left < clip.left || box.right > clip.right || box.top < clip.top || box.bottom > clip.bottom) return false;
          }
        }
        return true;
      };
      const eligible = (el) => {
        if (!el || el.closest('form, input, select, textarea, script, style, noscript, template, dialog, [role="dialog"], [contenteditable], [hidden], [inert], [aria-hidden="true"]')) return false;
        for (let parent = el; parent; parent = parent.parentElement) {
          const style = getComputedStyle(parent);
          if (style.display === 'none' || style.visibility !== 'visible' || style.opacity === '0') return false;
          if (parent.tagName === 'DETAILS' && !parent.open) {
            const summary = parent.querySelector(':scope > summary');
            if (!summary || !summary.contains(el)) return false;
          }
        }
        return true;
      };
      const read = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      const range = document.createRange();
      const text = [];
      let length = 0;
      for (let i = 0, node; i < 2000 && length < 6000 && (node = read.nextNode()); i++) {
        const el = node.parentElement;
        if (!eligible(el)) continue;
        range.selectNodeContents(node);
        const boxes = Array.from(range.getClientRects());
        if (!boxes.length || !boxes.every((box) => visible(box, el))) continue;
        const part = clean(node.textContent || '', 6000 - length);
        if (part) { text.push(part); length += part.length + 1; }
      }
      const targets = [];
      const controls = [];
      const elements = document.querySelectorAll('a[href], summary, button[type="button"][popovertarget]');
      for (let i = 0; i < elements.length && i < 2000 && targets.length < 20; i++) {
        const el = elements[i];
        if (!eligible(el) || !visible(el.getBoundingClientRect(), el) ||
            el.matches(':disabled, [aria-disabled="true"]')) continue;
        const name = clean(el.getAttribute('aria-label') || el.innerText || el.querySelector('img[alt]')?.alt || '', 160);
        if (!name) continue;
        if (el.tagName === 'A') {
          if (el.hasAttribute('download') || el.hasAttribute('ping')) continue;
          const url = new URL(el.href, location.href);
          if (url.protocol !== 'https:' || url.username || url.password || url.href.length > 2048) continue;
          targets.push({name, kind: 'link', url: url.href, newTab: el.target.toLowerCase() === '_blank'});
          controls.push(null);
        } else if (el.tagName === 'SUMMARY' && el.parentElement?.tagName === 'DETAILS' &&
                   el.parentElement.querySelector(':scope > summary') === el) {
          targets.push({name, kind: 'disclosure'});
          controls.push(() => { el.parentElement.open = !el.parentElement.open; });
        } else if (el.tagName === 'BUTTON' && !el.form && !el.hasAttribute('command')) {
          const target = el.popoverTargetElement;
          if (!target?.hasAttribute('popover') || typeof target.showPopover !== 'function') continue;
          const action = el.popoverTargetAction;
          targets.push({name, kind: 'menu'});
          controls.push(() => {
            if (target.matches(':popover-open')) {
              if (action !== 'show') target.hidePopover();
            } else if (action !== 'hide') target.showPopover();
          });
        }
      }
      return {doc: {url: location.href.slice(0, 2048), title: clean(document.title || '', 160), text: text.join('\n'), targets}, controls};
    }
""".trimIndent()

internal val BrowserDocumentScript = "(() => { $BrowserProbe; const page = probe(); return page ? JSON.stringify(page.doc) : null; })()"

internal fun browserControlScript(document: BrowserDocument, index: Int, target: BrowserTarget): String {
    require(index in document.targets.indices && target.kind in setOf("disclosure", "menu"))
    val url = JsonPrimitive(document.url)
    val title = JsonPrimitive(document.title)
    val text = JsonPrimitive(document.text)
    val name = JsonPrimitive(target.name)
    val kind = JsonPrimitive(target.kind)
    return """
        (() => {
          $BrowserProbe;
          const page = probe();
          if (!page || page.doc.url !== $url || page.doc.title !== $title || page.doc.text !== $text) return null;
          const target = page.doc.targets[$index];
          const activate = page.controls[$index];
          if (!target || !activate || target.name !== $name || target.kind !== $kind) return null;
          activate();
          return JSON.stringify({activated: true});
        })()
    """.trimIndent()
}
