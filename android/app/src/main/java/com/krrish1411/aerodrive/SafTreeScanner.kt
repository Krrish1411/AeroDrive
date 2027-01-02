package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract

data class FolderFileEntry(val uri: Uri, val relativePath: String, val sizeBytes: Long, val mimeType: String)
data class FolderScanResult(val rootName: String, val entries: List<FolderFileEntry>, val dirs: List<String>, val totalBytes: Long)
typealias UploadProgressFn = (bytesDone: Long, bytesTotal: Long, partsDone: Int, partsTotal: Int, activeName: String) -> Unit

internal object SafTreeScanner {
    private const val MAX_SCAN_DEPTH = 32
    internal const val MAX_SCAN_ENTRIES = 10_000

    fun disambiguateName(sanitizedName: String, usedNames: MutableSet<String>): String {
        if (usedNames.add(sanitizedName)) return sanitizedName
        var idx = 1
        while (true) {
            val candidate = SafDownloadUtils.appendDuplicateSuffix(sanitizedName, idx)
            if (usedNames.add(candidate)) return candidate
            idx++
        }
    }

    fun scanTree(context: Context, treeUri: Uri): FolderScanResult {
        val resolver = context.contentResolver
        val rootDocId = DocumentsContract.getTreeDocumentId(treeUri)
        val rootDocUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, rootDocId)
        var rootName = "Folder"
        resolver.query(rootDocUri, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) rootName = c.getString(0)
        }
        val entries = mutableListOf<FolderFileEntry>()
        val dirs = mutableListOf<String>()
        val visited = mutableSetOf(rootDocId)
        var totalBytes = 0L

        fun walk(docId: String, prefix: String, depth: Int) {
            if (depth > MAX_SCAN_DEPTH) throw IllegalStateException("folder_too_deep")
            val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, docId)
            val cols = arrayOf(
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
                DocumentsContract.Document.COLUMN_SIZE
            )
            val usedInDir = mutableSetOf<String>()
            resolver.query(childrenUri, cols, null, null, null)?.use { c ->
                while (c.moveToNext()) {
                    val childId = c.getString(0) ?: continue
                    val rawName = c.getString(1) ?: continue
                    if (rawName == ".DS_Store" || rawName == "Thumbs.db") continue
                    val name = disambiguateName(SafFolderHelper.sanitizeName(rawName), usedInDir)
                    val mime = c.getString(2) ?: "application/octet-stream"
                    val cursorSize = if (c.isNull(3)) null else c.getLong(3)
                    val rel = if (prefix.isEmpty()) name else "$prefix/$name"
                    if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                        if (!visited.add(childId)) continue
                        if (entries.size + dirs.size >= MAX_SCAN_ENTRIES) {
                            throw IllegalStateException("folder_too_large")
                        }
                        dirs.add(rel)
                        walk(childId, rel, depth + 1)
                    } else {
                        if (entries.size + dirs.size >= MAX_SCAN_ENTRIES) {
                            throw IllegalStateException("folder_too_large")
                        }
                        val docUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, childId)
                        val size = SafMetaHelper.resolveUnknownSize(context, docUri, cursorSize)
                        entries.add(FolderFileEntry(docUri, rel, size, mime))
                        if (size > 0L) totalBytes += size
                    }
                }
            }
        }
        walk(rootDocId, "", 0)
        return FolderScanResult(rootName, entries, dirs, totalBytes)
    }
}
