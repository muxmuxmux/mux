package io.most.shared

import java.io.File

internal actual fun removeAvatarCrop(path: String) {
    runCatching { File(path).delete() }
}
