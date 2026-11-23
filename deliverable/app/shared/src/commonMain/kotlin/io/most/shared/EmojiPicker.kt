package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.material3.OutlinedTextField
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.background
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The emoji picker of the composer and of reactions (views.md "Attachments and emoji").

/** Emoji by category; the system font draws them. Each string is split on spaces. */
val EmojiCategories: List<Pair<String, List<String>>> = listOf(
    "😀" to "😀 😃 😄 😁 😆 😅 🤣 😂 🙂 🙃 🫠 😉 😊 😇 🥰 😍 🤩 😘 😗 ☺️ 😚 😙 🥲 😋 😛 😜 🤪 😝 🤑 🤗 🤭 🫢 🫣 🤫 🤔 🫡 🤐 🤨 😐 😑 😶 🫥 😏 😒 🙄 😬 😮‍💨 🤥 😌 😔 😪 🤤 😴 😷 🤒 🤕 🤢 🤮 🤧 🥵 🥶 🥴 😵 🤯 🤠 🥳 🥸 😎 🤓 🧐 😕 🫤 😟 🙁 ☹️ 😮 😯 😲 😳 🥺 🥹 😦 😧 😨 😰 😥 😢 😭 😱 😖 😣 😞 😓 😩 😫 🥱 😤 😡 😠 🤬 😈 👿 💀 💩 🤡 👻 👽 🤖 😺 😸 😹 😻 😼 😽 🙀 😿 😾".split(" "),
    "👍" to "👋 🤚 🖐️ ✋ 🖖 👌 🤌 🤏 ✌️ 🤞 🫰 🤟 🤘 🤙 👈 👉 👆 👇 ☝️ 🫵 👍 👎 ✊ 👊 🤛 🤜 👏 🙌 🫶 👐 🤲 🤝 🙏 ✍️ 💅 🤳 💪 🦾 🦵 🦶 👂 👃 🧠 🫀 👀 👁️ 👅 👄 🫦 👶 🧒 👦 👧 🧑 👱 👨 🧔 👩 🧓 👴 👵 🙍 🙎 🙅 🙆 💁 🙋 🧏 🙇 🤦 🤷 👮 🕵️ 💂 👷 🤴 👸 👳 🧕 🤵 👰 🤰 🤱 👼 🎅 🤶 🦸 🦹 🧙 🧚 🧛 🧜 🧝 🧞 🧟 💆 💇 🚶 🧍 🧎 🏃 💃 🕺 👯 🧖 🧗 🤺 🏇 ⛷️ 🏂 🏌️ 🏄 🚣 🏊 ⛹️ 🏋️ 🚴 🚵 🤸 🤼 🤽 🤾 🤹 🧘 🛀 🛌 👭 👫 👬 💏 💑 👪".split(" "),
    "❤️" to "❤️ 🧡 💛 💚 💙 💜 🖤 🤍 🤎 🩷 🩵 🩶 💔 ❣️ 💕 💞 💓 💗 💖 💘 💝 💟 ❤️‍🔥 ❤️‍🩹 💌 💋 💯 💢 💥 💫 💦 💨 🕳️ 💬 👁️‍🗨️ 🗨️ 🗯️ 💭 💤 ✨ 🌟 ⭐ 🔥 🎉 🎊 🎈 🎁 🎀 🏆 🥇 🥈 🥉 ⚽ 🏀 🏈 ⚾ 🎾 🏐 🏉 🎱 🏓 🏸 🥊 🎯 🎮 🎲 🧩 🎨 🎭 🎤 🎧 🎼 🎹 🥁 🎷 🎺 🎸 🎻 🎬".split(" "),
    "🐶" to "🐶 🐱 🐭 🐹 🐰 🦊 🐻 🐼 🐻‍❄️ 🐨 🐯 🦁 🐮 🐷 🐸 🐵 🙈 🙉 🙊 🐔 🐧 🐦 🐤 🦆 🦅 🦉 🦇 🐺 🐗 🐴 🦄 🐝 🪱 🐛 🦋 🐌 🐞 🐜 🪲 🕷️ 🦂 🐢 🐍 🦎 🐙 🦑 🦐 🦀 🐡 🐠 🐟 🐬 🐳 🐋 🦈 🐊 🐅 🐆 🦓 🦍 🐘 🦛 🦏 🐪 🦒 🦘 🐃 🐄 🐎 🐖 🐏 🐑 🐐 🦌 🐕 🐩 🐈 🐓 🦃 🦚 🦜 🦢 🕊️ 🐇 🦝 🦨 🦡 🦫 🦦 🦥 🐁 🐀 🐿️ 🦔 🌵 🎄 🌲 🌳 🌴 🌱 🌿 ☘️ 🍀 🍁 🍂 🍃 🌷 🌹 🥀 🌺 🌸 🌼 🌻 🌞 🌝 🌚 🌙 🌎 🪐 ☀️ 🌤️ ⛅ 🌧️ ⛈️ 🌩️ ❄️ ☃️ ⛄ 🌈 ☔ 🌊".split(" "),
    "🍕" to "🍏 🍎 🍐 🍊 🍋 🍌 🍉 🍇 🍓 🫐 🍈 🍒 🍑 🥭 🍍 🥥 🥝 🍅 🍆 🥑 🥦 🥬 🥒 🌶️ 🫑 🌽 🥕 🧄 🧅 🥔 🍠 🥐 🥯 🍞 🥖 🥨 🧀 🥚 🍳 🧈 🥞 🧇 🥓 🥩 🍗 🍖 🌭 🍔 🍟 🍕 🥪 🌮 🌯 🥗 🍝 🍜 🍲 🍛 🍣 🍱 🥟 🍤 🍙 🍚 🍘 🍥 🥮 🍢 🍡 🍧 🍨 🍦 🥧 🧁 🍰 🎂 🍮 🍭 🍬 🍫 🍿 🍩 🍪 🌰 🥜 🍯 🥛 ☕ 🍵 🧃 🥤 🧋 🍶 🍺 🍻 🥂 🍷 🥃 🍸 🍹 🧉 🍾 🧊 🥄 🍴 🍽️".split(" "),
    "✈️" to "🚗 🚕 🚙 🚌 🚎 🏎️ 🚓 🚑 🚒 🚐 🛻 🚚 🚛 🚜 🛵 🏍️ 🚲 🛴 🚨 🚔 🚍 🚘 🚖 🚡 🚠 🚟 🚃 🚋 🚞 🚝 🚄 🚅 🚈 🚂 🚆 🚇 🚊 🚉 ✈️ 🛫 🛬 🛩️ 💺 🛰️ 🚀 🛸 🚁 🛶 ⛵ 🚤 🛥️ 🛳️ ⛴️ 🚢 ⚓ ⛽ 🚧 🚦 🚥 🗺️ 🗿 🗽 🗼 🏰 🏯 🏟️ 🎡 🎢 🎠 ⛲ ⛱️ 🏖️ 🏝️ 🏜️ 🌋 ⛰️ 🏔️ 🗻 🏕️ ⛺ 🏠 🏡 🏘️ 🏚️ 🏗️ 🏭 🏢 🏬 🏣 🏤 🏥 🏦 🏨 🏪 🏫 🏩 💒 🏛️ ⛪ 🕌 🕍 🛕 🕋 ⛩️ 🌅 🌄 🌠 🎇 🎆 🌇 🌆 🏙️ 🌃 🌌 🌉 🌁".split(" "),
    "💡" to "⌚ 📱 💻 ⌨️ 🖥️ 🖨️ 🖱️ 💽 💾 💿 📀 📷 📸 📹 🎥 📞 ☎️ 📺 📻 🎙️ ⏰ ⌛ ⏳ 📡 🔋 🔌 💡 🔦 🕯️ 💸 💵 💶 💷 💰 💳 💎 ⚖️ 🧰 🔧 🔨 ⚒️ 🛠️ ⛏️ 🔩 ⚙️ 🧱 ⛓️ 🧲 🔫 💣 🧨 🪓 🔪 🗡️ ⚔️ 🛡️ 🚬 ⚰️ 🔮 📿 🧿 💈 ⚗️ 🔭 🔬 💊 💉 🩸 🧬 🦠 🧫 🧪 🌡️ 🧹 🧺 🧻 🚽 🚰 🚿 🛁 🧼 🪥 🪒 🧽 🧴 🛎️ 🔑 🗝️ 🚪 🪑 🛋️ 🛏️ 🧸 🖼️ 🛍️ 🛒 🎟️ 🎫 ✉️ 📩 📨 📧 💌 📥 📤 📦 🏷️ 📪 📫 📬 📭 📮 📜 📃 📄 📑 🧾 📊 📈 📉 🗒️ 🗓️ 📆 📅 🗑️ 📇 🗃️ 🗳️ 🗄️ 📋 📁 📂 🗂️ 🗞️ 📰 📓 📔 📒 📕 📗 📘 📙 📚 📖 🔖 🧷 🔗 📎 🖇️ 📐 📏 🧮 📌 📍 ✂️ 🖊️ 🖋️ ✒️ 🖌️ 🖍️ 📝 ✏️ 🔍 🔎 🔏 🔐 🔒 🔓".split(" "),
    "✅" to "✅ ☑️ ✔️ ❌ ❎ ➕ ➖ ➗ ✖️ ♾️ ‼️ ⁉️ ❓ ❔ ❕ ❗ 〰️ ⚠️ 🚸 ⛔ 🚫 🚳 🚭 🚯 🚱 🚷 📵 🔞 ☢️ ☣️ ⬆️ ↗️ ➡️ ↘️ ⬇️ ↙️ ⬅️ ↖️ ↕️ ↔️ ↩️ ↪️ ⤴️ ⤵️ 🔃 🔄 🔙 🔚 🔛 🔜 🔝 🛐 ⚛️ ☮️ ☯️ ♈ ♉ ♊ ♋ ♌ ♍ ♎ ♏ ♐ ♑ ♒ ♓ 🔀 🔁 🔂 ▶️ ⏩ ⏭️ ⏯️ ◀️ ⏪ ⏮️ 🔼 ⏫ 🔽 ⏬ ⏸️ ⏹️ ⏺️ 🎦 🔅 🔆 📶 📳 📴 ♻️ 🔱 📛 🔰 ⭕ 🆗 🆕 🆓 🆒 🆙 🆘 🔴 🟠 🟡 🟢 🔵 🟣 🟤 ⚫ ⚪ 🟥 🟧 🟨 🟩 🟦 🟪 🟫 ⬛ ⬜ 🔶 🔷 🔸 🔹 🔺 🔻 💠 🔘 🔳 🔲 🏁 🚩 🎌 🏴 🏳️ 🏳️‍🌈 🇸🇰 🇨🇿 🇲🇳 🇪🇺 🇺🇸 🇬🇧 🇩🇪 🇫🇷 🇮🇹 🇪🇸 🇦🇹 🇭🇺 🇵🇱 🇺🇦 🇯🇵 🇨🇳 🇰🇷".split(" "),
)

/** What the Stickers and GIFs tabs need: the chat's media features and how to send a pick. */
class StickerSource(
    val api: Api,
    val media: MediaFeatures,
    /** Sends a received sticker or GIF again (it points at the same stored file). */
    val onSendItem: (Item) -> Unit,
    /** Sends a GIF found by search. */
    val onSendGif: (GifResult) -> Unit,
)

suspend fun Api.setGiphyKey(key: String) {
    client.call("settings.set_giphy_key", buildJsonObject { put("text", key) })
}

suspend fun Api.giphyKey(): String =
    ((client.call("settings.get") as? JsonObject)?.get("giphy_key") as? JsonPrimitive)?.content.orEmpty()

/**
 * The one picker of the composer (views.md "Attachments and emoji"): Emoji, and with [stickers] the
 * Stickers and GIFs tabs. [allowed] non-empty limits the emoji (a chat that takes only some
 * reactions).
 */
@Composable
fun EmojiPickerDialog(
    allowed: List<String>, onPick: (String) -> Unit, onDismiss: () -> Unit, keepOpen: Boolean = true,
    stickers: StickerSource? = null,
) {
    var section by remember { mutableIntStateOf(0) }
    AlertDialog(
        onDismissRequest = onDismiss,
        text = {
            Column {
                if (stickers != null) {
                    Row(Modifier.fillMaxWidth().padding(bottom = 6.dp)) {
                        listOf("Emoji", "Stickers", "GIFs").forEachIndexed { i, name ->
                            Text(name, style = MaterialTheme.typography.labelLarge, textAlign = TextAlign.Center,
                                modifier = Modifier.weight(1f).clip(RoundedCornerShape(10.dp))
                                    .background(if (i == section) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface)
                                    .clickable { section = i }.padding(vertical = 6.dp))
                        }
                    }
                }
                when {
                    stickers == null || section == 0 -> EmojiGrid(allowed) { onPick(it); if (!keepOpen) onDismiss() }
                    section == 1 -> ReceivedGrid(stickers, wantStickers = true, onDismiss)
                    else -> GifTab(stickers, onDismiss)
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
    )
}

@Composable
private fun EmojiGrid(allowed: List<String>, onPick: (String) -> Unit) {
    var tab by remember { mutableIntStateOf(0) }
    val categories = if (allowed.isEmpty()) EmojiCategories else listOf("✓" to allowed)
    Column {
        if (categories.size > 1) {
            Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState())) {
                categories.forEachIndexed { i, (icon, _) ->
                    Text(icon, fontSize = 22.sp, modifier = Modifier.clip(RoundedCornerShape(10.dp))
                        .background(if (i == tab) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface)
                        .clickable { tab = i }.padding(horizontal = 8.dp, vertical = 4.dp))
                }
            }
        }
        LazyVerticalGrid(GridCells.Adaptive(44.dp), Modifier.heightIn(max = 360.dp).padding(top = 8.dp)) {
            items(categories[tab.coerceIn(0, categories.lastIndex)].second.filter { it.isNotBlank() }) { emoji ->
                Text(emoji, fontSize = 26.sp, textAlign = TextAlign.Center,
                    modifier = Modifier.aspectRatio(1f).clip(RoundedCornerShape(10.dp)).clickable { onPick(emoji) }.padding(4.dp))
            }
        }
    }
}

/** Received stickers, or received GIFs, newest first; tapping one asks to send it. */
@Composable
private fun ReceivedGrid(src: StickerSource, wantStickers: Boolean, onDismiss: () -> Unit) {
    val all by produceState<List<Item>?>(null) {
        value = try { src.api.recentStickers() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    val list = all?.filter { (it.eventType == "m.sticker") == wantStickers }
    val kind = if (wantStickers) "sticker" else "gif"
    val takes = src.media.kinds.containsKey(kind)
    var confirm by remember { mutableStateOf<Item?>(null) }
    Column {
        if (!takes) Note(if (wantStickers) "This chat does not take stickers." else "This chat does not take GIFs.")
        when {
            list == null -> Note("Loading…")
            list.isEmpty() -> Note(if (wantStickers) "Stickers you receive show up here." else "GIFs you receive show up here.")
            else -> LazyVerticalGrid(GridCells.Fixed(3), Modifier.heightIn(max = 360.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(list, key = { it.id }) { item ->
                    val bmp by produceState<ImageBitmap?>(null, item.blobRef) {
                        value = src.api.mediaPath("mxc://most.local/${item.blobRef}")?.let {
                            if (item.isVideo()) loadVideoFrame(it, 240) else loadImageFile(it, 240)
                        }
                    }
                    Box(Modifier.aspectRatio(1f).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable(enabled = takes) { confirm = item }, contentAlignment = Alignment.Center) {
                        bmp?.let { Image(it, contentDescription = item.summary, contentScale = ContentScale.Fit, modifier = Modifier.fillMaxWidth()) }
                            ?: Text(if (wantStickers) "Sticker" else "GIF", style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
        }
    }
    confirm?.let { item ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(if (wantStickers) "Send this sticker?" else "Send this GIF?") },
            confirmButton = { TextButton(onClick = { confirm = null; onDismiss(); src.onSendItem(item) }) { Text("Send") } },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Cancel") } },
        )
    }
}

/** Received GIFs, plus search once the user has added a Giphy key (chat-networks.md "GIF search"). */
@Composable
private fun GifTab(src: StickerSource, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val services = rememberDeviceServices()
    var key by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { key = try { src.api.giphyKey() } catch (e: Exception) { e.rethrowCancellation(); "" } }
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<GifResult>?>(null) }
    var keyDraft by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf<GifResult?>(null) }
    val k = key
    Column {
        if (k != null && k.isNotBlank()) {
            OutlinedTextField(query, { query = it }, singleLine = true, placeholder = { Text("Search GIFs") }, modifier = Modifier.fillMaxWidth())
            LaunchedEffect(query) {
                if (query.isBlank()) { results = null; return@LaunchedEffect }
                delay(400)
                results = services.searchGifs(k, query)
            }
        }
        val found = results
        if (found != null) {
            if (found.isEmpty()) Note("No GIFs found.")
            else LazyVerticalGrid(GridCells.Fixed(3), Modifier.heightIn(max = 340.dp).padding(top = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(found, key = { it.id }) { g ->
                    val bmp by produceState<ImageBitmap?>(null, g.previewUrl) {
                        value = services.download(g.previewUrl, "gif-preview.gif")?.let { loadImageFile(it, 240) }
                    }
                    Box(Modifier.aspectRatio(1f).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable(enabled = src.media.kinds.containsKey("gif")) { confirm = g }, contentAlignment = Alignment.Center) {
                        bmp?.let { Image(it, contentDescription = g.title, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxWidth()) }
                            ?: Text("GIF", style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
        } else {
            ReceivedGrid(src, wantStickers = false, onDismiss)
        }
        if (k != null && k.isBlank()) {
            Note("To search GIFs, add a free Giphy API key: sign in at developers.giphy.com, create an API app and paste its key here.")
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(keyDraft, { keyDraft = it }, singleLine = true, placeholder = { Text("Giphy API key") }, modifier = Modifier.weight(1f))
                TextButton(enabled = keyDraft.isNotBlank(), onClick = {
                    val v = keyDraft.trim()
                    scope.launch { if (runAction { src.api.setGiphyKey(v) } == null) key = v }
                }) { Text("Save") }
            }
        }
    }
    confirm?.let { g ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text("Send this GIF?") },
            confirmButton = { TextButton(onClick = { confirm = null; onDismiss(); src.onSendGif(g) }) { Text("Send") } },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun Note(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(vertical = 8.dp))
}
