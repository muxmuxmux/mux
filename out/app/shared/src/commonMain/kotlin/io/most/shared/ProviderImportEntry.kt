package io.most.shared

/** Entering, checking or retrying an import never authorizes an export request. */
internal fun providerImportEntryMode(status: FileImportStatus): AccountExportMode =
    if (status.exportIssue == "reauth_required") AccountExportMode.Resume else AccountExportMode.Check

internal fun linkedProviderExportGuide(owner: Account, network: String): AccountExportGuide? =
    AccountExportGuide.forNetwork(network)?.takeIf {
        owner.network == it.network && !owner.isPeerOnly && !owner.importedPlaceholder
    }
