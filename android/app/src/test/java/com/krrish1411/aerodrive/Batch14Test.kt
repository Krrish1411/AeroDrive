package com.krrish1411.aerodrive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class Batch14Test {
    @Test
    fun safTransferRegistryTracksAndCancelsJobs() {
        val dl = SafTransferRegistry.ActiveDownload()
        SafTransferRegistry.activeDownloads["dl-1"] = dl
        assertTrue(SafTransferRegistry.hasActiveTransfers())
        assertTrue(SafTransferRegistry.cancelDownload("dl-1"))
        assertTrue(dl.cancelled)
        SafTransferRegistry.activeDownloads.remove("dl-1")
        assertFalse(SafTransferRegistry.hasActiveTransfers())
    }

    @Test
    fun sanitizeNameStripsTraversalAndControls() {
        assertEquals("file", SafFolderHelper.sanitizeName(".."))
        assertEquals("a_b", SafFolderHelper.sanitizeName("a/b"))
        assertEquals("hello", SafFolderHelper.sanitizeName("hello\u0000\r\n"))
    }
}
