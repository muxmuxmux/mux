package io.most.app

import java.net.URI

internal fun takeoutSetupHost(url: String?): String? {
    val address = runCatching { URI(url ?: return null) }.getOrNull() ?: return null
    return address.host?.lowercase()?.takeIf {
        address.scheme == "https" && address.rawUserInfo == null && address.port in setOf(-1, 443) &&
            it in setOf("accounts.google.com", "takeout.google.com")
    }
}

internal fun takeoutAccountEmail(label: String): String? =
    Regex("[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\\.[A-Za-z]{2,}").findAll(label).singleOrNull()?.value

/** Bounded observation of account evidence in the current foreground document. */
internal class TakeoutSignIn {
    data class Read(val navigation: Int, val url: String)
    data class Observation(val label: String?)

    private var navigation = 0
    private var attempts = 0
    private var inFlight = false
    val pending get() = attempts > 0

    fun restart() {
        stop()
        attempts = 8
    }

    fun stop() {
        navigation++
        attempts = 0
        inFlight = false
    }

    fun next(url: String): Read? {
        if (!pending || inFlight || takeoutSetupHost(url) != "takeout.google.com") return null
        attempts--
        inFlight = true
        return Read(navigation, url)
    }

    fun complete(read: Read, currentUrl: String?, documentUrl: String?, label: String?): Observation? {
        if (read.navigation != navigation || !inFlight) return null
        inFlight = false
        if (read.url != currentUrl) return null
        val account = label?.takeIf {
            read.url == documentUrl && it.trim().startsWith("Google Account:", ignoreCase = true) && takeoutAccountEmail(it) != null
        }
        return Observation(account)
    }
}

/** Read only the current Takeout account indicator, never the Google Accounts verification form. */
internal val takeoutSignInAccountScript = """(function(){try{
var page=new URL(location.href);
if(page.protocol!=='https:'||page.hostname!=='takeout.google.com'||
   (page.port&&page.port!=='443')||page.username||page.password)return null;
function visible(e){
 if(e.closest('[inert],[aria-hidden=true]'))return false;
 var r=e.getBoundingClientRect();
 if(!r.width||!r.height)return false;
 for(var p=e;p;p=p.parentElement){var s=getComputedStyle(p);
   if(s.visibility!=='visible'||Number(s.opacity)===0||s.display==='none')return false;}
 return true;
}
if(Array.from(document.querySelectorAll('input[type=password],input[autocomplete=one-time-code]')).some(visible))return null;
var labels=Array.from(document.querySelectorAll('[aria-label]')).filter(function(e){
 return visible(e)&&(e.getAttribute('aria-label')||'').trim().toLowerCase().startsWith('google account:');
});
return {url:location.href, account:labels.length===1?labels[0].getAttribute('aria-label').slice(0,512):''};
}catch(e){return null;}})()"""
