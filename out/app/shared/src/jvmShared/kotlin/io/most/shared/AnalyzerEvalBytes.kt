package io.most.shared

import java.io.InputStream

internal fun InputStream.matchesAnalyzerEval(expected: ByteArray): Boolean =
    expected.all { byte -> read() == (byte.toInt() and 0xff) } && read() == -1
