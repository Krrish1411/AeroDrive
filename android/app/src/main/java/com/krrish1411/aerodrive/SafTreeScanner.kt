package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract

data class FolderFileEntry(val uri: Uri, val relativePath: String, val sizeBytes: Long, val mimeType: String)
data class FolderScanResult(val rootName: String, val entries: List<FolderFileEntry>, val dirs: List<String>, val totalBytes: Long)
typealias UploadProgressFn = (bytesDone: Long, bytesTotal: Long, partsDone: Int, partsTotal: Int, activeName: String) -> Unit

internal object SafTreeScanner {
    private const val MAX_SCAN_DEPTH = 32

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
        var totalBytes = 0L

        fun walk(docId: String, prefix: String, depth: Int) {
            if (depth > MAX_SCAN_DEPTH) return
            val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, docId)
            val cols = arrayOf(
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
                DocumentsContract.Document.COLUMN_SIZE
            )
            resolver.query(childrenUri, cols, null, null, null)?.use { c ->
                while (c.moveToNext()) {
                    val childId = c.getString(0) ?: continue
                    val rawName = c.getString(1) ?: continue
                    val name = SafFolderHelper.sanitizeName(rawName)
                    val mime = c.getString(2) ?: "application/octet-stream"
                    val cursorSize = if (c.isNull(3)) null else c.getLong(3)
                    if (rawName == ".DS_Store" || rawName == "Thumbs.db") continue
                    val rel = if (prefix.isEmpty()) name else "$prefix/$name"
                    if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                        dirs.add(rel)
                        walk(childId, rel, depth + 1)
                    } else {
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
