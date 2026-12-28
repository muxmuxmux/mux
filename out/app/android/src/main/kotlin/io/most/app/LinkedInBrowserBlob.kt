package io.most.app

import android.content.Context
import android.util.Base64
import android.webkit.WebView
import java.io.File
import java.net.URI
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive

internal const val LINKED_IN_BLOB_CHUNK_BYTES = 48 * 1024
private const val BLOB_TIMEOUT_MS = 90_000L
private val blobPath = Regex("/[A-Za-z0-9_-]{1,128}")
private val linkedInExportPolicy = exportPolicy(io.most.shared.AccountExportGuide.LinkedIn)

internal fun verifiedLinkedInBrowserBlob(url: String, selectedPage: String): Boolean = runCatching {
    if (!linkedInExportPolicy.acceptsSetup(selectedPage)) return false
    val blob = URI(url)
    if (blob.scheme != "blob" || blob.rawFragment != null || !blob.isOpaque) return false
    val origin = URI(blob.rawSchemeSpecificPart)
    origin.scheme == "https" && origin.host == "www.linkedin.com" && origin.port in setOf(-1, 443) &&
        origin.rawUserInfo == null && origin.rawQuery == null && origin.rawFragment == null &&
        blobPath.matches(origin.rawPath.orEmpty())
}.getOrDefault(false)

internal fun linkedInBlobCallbackMatches(
    signal: ArchiveDownloadSignal,
    selectedPage: String,
    selectedGeneration: Int?,
    currentGeneration: Int?,
): Boolean = selectedGeneration != null && currentGeneration == selectedGeneration &&
    signal.navigationGeneration == selectedGeneration && signal.navigationSource == selectedPage &&
    verifiedLinkedInBrowserBlob(signal.url, selectedPage)

internal sealed interface LinkedInArchiveTarget {
    data class Https(val url: URI) : LinkedInArchiveTarget
    data object BrowserBlob : LinkedInArchiveTarget
}

internal fun linkedInArchiveTarget(
    signal: ArchiveDownloadSignal,
    selectedPage: String,
    selectedGeneration: Int?,
    currentGeneration: Int?,
): LinkedInArchiveTarget? {
    if (signal.url.startsWith("blob:")) {
        return LinkedInArchiveTarget.BrowserBlob.takeIf {
            linkedInBlobCallbackMatches(signal, selectedPage, selectedGeneration, currentGeneration)
        }
    }
    return verifiedLinkedInDownloadUrl(signal.url, selectedPage)?.let { LinkedInArchiveTarget.Https(it) }
}

/** All retained JS state belongs to one verified document and uses a single bounded chunk. */
internal class LinkedInBlobScript(selectedPage: String, blob: String, token: String) {
    private val page = JsonPrimitive(selectedPage)
    private val url = JsonPrimitive(blob)
    private val key = JsonPrimitive(token)
    private val sameDocument = "location.href===$page&&location.origin==='https://www.linkedin.com'"

    val open = """(function(){
if(!($sameDocument)||window[$key]!==undefined)return false;
const state={status:'opening',blob:null,chunk:null,at:-1,controller:new AbortController()};
window[$key]=state;
fetch($url,{credentials:'omit',redirect:'error',signal:state.controller.signal}).then(async response=>{
  if(window[$key]!==state)return;
  const length=Number(response.headers.get('Content-Length'));
  if(!response.ok||!Number.isSafeInteger(length)||length<4){state.status='download';return;}
  if(length>$LINKED_IN_ARCHIVE_MAX_BYTES){state.status='storage';return;}
  const mime=(response.headers.get('Content-Type')||'').split(';')[0].trim().toLowerCase();
  if(!['','application/zip','application/x-zip-compressed','application/octet-stream'].includes(mime)){
    state.status=mime==='text/html'?'link_response':'archive_not_zip';return;
  }
  const blob=await response.blob();
  if(window[$key]!==state)return;
  if(blob.size!==length){state.status='download';return;}
  state.blob=blob;
  state.status='ready:'+length;
}).catch(()=>{if(window[$key]===state)state.status='download';});
return true;
})()"""

    val status = """(function(){
if(!($sameDocument)||!window[$key])return 'link_origin';
return window[$key].status;
})()"""

    fun next(start: Long, end: Long) = """(function(){
if(!($sameDocument)||!window[$key])return 'link_origin';
const state=window[$key];
if(!state.blob||$start<0||$end<=$start||$end>state.blob.size||$end-$start>$LINKED_IN_BLOB_CHUNK_BYTES)return 'download';
if(state.at===$start){
  if(state.chunk===null)return 'opening';
  if(state.chunk==='download')return state.chunk;
  const data=state.chunk;
  state.chunk=null;
  return 'chunk:'+data;
}
state.at=$start;state.chunk=null;
state.blob.slice($start,$end).arrayBuffer().then(buffer=>{
  if(window[$key]!==state||state.at!==$start)return;
  let raw='';
  for(const byte of new Uint8Array(buffer))raw+=String.fromCharCode(byte);
  state.chunk=btoa(raw);
}).catch(()=>{if(window[$key]===state&&state.at===$start)state.chunk='download';});
return 'opening';
})()"""

    val close = """(function(){
if($sameDocument&&window[$key]){window[$key].controller.abort();delete window[$key];}
})()"""
}

internal fun validLinkedInArchivePrefix(first: ByteArray): Boolean =
    first.size >= 4 && first[0] == 0x50.toByte() && first[1] == 0x4b.toByte() &&
        first[2] == 0x03.toByte() && first[3] == 0x04.toByte()

internal suspend fun importLinkedInBrowserBlob(
    context: Context,
    web: WebView,
    accountId: String,
    archiveKey: String,
    partial: Boolean,
    selectedPage: String,
    signal: ArchiveDownloadSignal,
    selectedGeneration: Int?,
    navigationCurrent: () -> Int?,
    bindingCurrent: () -> Boolean,
) {
    fun current() = bindingCurrent() && web.url == selectedPage &&
        linkedInBlobCallbackMatches(signal, selectedPage, selectedGeneration, navigationCurrent())
    if (!current()) throw ReadyArchiveFailure("link_origin")
    val script = LinkedInBlobScript(selectedPage, signal.url, "muxLinkedInBlob_" + UUID.randomUUID().toString().replace("-", ""))

    suspend fun read(scriptText: String): String = withContext(Dispatchers.Main.immediate) {
        if (!current()) throw ReadyArchiveFailure("link_origin")
        val response = web.evaluateProviderPage(scriptText)
        if (!current()) throw ReadyArchiveFailure("link_origin")
        if (response.length > 4 * ((LINKED_IN_BLOB_CHUNK_BYTES + 2) / 3) + 16) throw ReadyArchiveFailure("download")
        if (response == "true") "true" else runCatching {
            Json.parseToJsonElement(response).jsonPrimitive.content
        }.getOrDefault("download")
    }

    suspend fun settled(scriptText: String): String {
        while (true) {
            val value = read(scriptText)
            if (value != "opening") return value
            delay(8)
        }
    }

    try {
        withContext(Dispatchers.IO) {
            val staged = File.createTempFile("linkedin-archive-", ".zip", context.cacheDir)
            try {
                val stagedArchive = withTimeoutOrNull(BLOB_TIMEOUT_MS) {
                    if (read(script.open) != "true") throw ReadyArchiveFailure("link_origin")
                    val status = settled(script.status)
                    val length = status.takeIf { it.startsWith("ready:") }?.removePrefix("ready:")?.toLongOrNull()
                        ?: throw ReadyArchiveFailure(status.takeIf { it in setOf("storage", "link_origin", "link_response",
                            "archive_not_zip") } ?: "download")
                    if (length !in 4L..LINKED_IN_ARCHIVE_MAX_BYTES || length + LINKED_IN_ARCHIVE_SPACE_RESERVE > context.cacheDir.usableSpace)
                        throw ReadyArchiveFailure("storage")
                    staged.outputStream().buffered().use { output ->
                        var offset = 0L
                        while (offset < length) {
                            currentCoroutineContext().ensureActive()
                            val end = minOf(length, offset + LINKED_IN_BLOB_CHUNK_BYTES)
                            val count = (end - offset).toInt()
                            val result = settled(script.next(offset, end))
                            if (result == "link_origin") throw ReadyArchiveFailure("link_origin")
                            val encoded = result.takeIf { it.startsWith("chunk:") }?.removePrefix("chunk:")
                                ?.takeIf { it.length == 4 * ((count + 2) / 3) } ?: throw ReadyArchiveFailure("download")
                            val bytes = runCatching { Base64.decode(encoded, Base64.NO_WRAP) }.getOrNull()
                                ?.takeIf { it.size == count } ?: throw ReadyArchiveFailure("download")
                            if (offset == 0L && !validLinkedInArchivePrefix(bytes)) throw ReadyArchiveFailure("archive_not_zip")
                            if (count + LINKED_IN_ARCHIVE_SPACE_RESERVE > context.cacheDir.usableSpace) throw ReadyArchiveFailure("storage")
                            output.write(bytes)
                            offset = end
                        }
                    }
                    true
                }
                if (stagedArchive != true) throw ReadyArchiveFailure("link_timeout")
                if (!withContext(Dispatchers.Main.immediate) { current() }) throw ReadyArchiveFailure("link_origin")
                importLinkedInStagedArchive(accountId, archiveKey, partial, staged)
            } finally {
                staged.delete()
            }
        }
    } finally {
        withContext(NonCancellable + Dispatchers.Main.immediate) {
            if (web.url == selectedPage && navigationCurrent() == selectedGeneration) web.evaluateProviderPage(script.close)
        }
    }
}
