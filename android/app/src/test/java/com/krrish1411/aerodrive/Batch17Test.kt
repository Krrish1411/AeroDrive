package com.krrish1411.aerodrive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.FileNotFoundException
import java.io.IOException

class Batch17Test {

    @Test
    fun streamAndUploadPathAllowlistsBlockInjection() {
        assertTrue(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1"))
        assertTrue(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?job_id=dl-a-123"))
        assertTrue(SafZipValidator.isSafeStreamPath("/api/v1/download/normal/n1"))
        assertTrue(SafZipValidator.isSafeStreamPath("/api/v1/download/vault/n2?job_id=dl-a-456"))
        assertTrue(SafZipValidator.isSafeStreamPath("/api/v1/transfers/download-batch-zip?drive=normal&ids=n1,n2&name=bundle.zip&job_id=dl-b-1"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/transfers/download-batch-zip/extra"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/config/export"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/nodes"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?foo=bar"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?job_id=1&evil=2"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?job_id=1\nX-Inject: 1"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?job_id=1%0d%0a"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/normal/n1?"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/%2e%2e/nodes"))
        assertFalse(SafZipValidator.isSafeStreamPath("/api/v1/stream/a\\b"))

        assertTrue(SafZipValidator.isSafeUploadPath("/api/v1/transfers/upload"))
        assertTrue(SafZipValidator.isSafeUploadPath("/api/v1/transfers/upload-zip"))
        assertFalse(SafZipValidator.isSafeUploadPath("/api/v1/transfers/upload?drive=vault"))
        assertFalse(SafZipValidator.isSafeUploadPath("/api/v1/nodes/folder"))
    }

    @Test
    fun zipEocdRejectsDummy22ByteArchiveAndValidatesBounds() {
        val dummy = ByteArray(22)
        dummy[0] = 0x50; dummy[1] = 0x4B; dummy[2] = 0x05; dummy[3] = 0x06
        assertFalse(SafZipValidator.hasZipEocdSignature(dummy, 22L))

        val validTail = ByteArray(40)
        // EOCD at index 18 (file offset 18), CD size=10, CD offset=8 -> 8+10 <= 18
        validTail[18] = 0x50; validTail[19] = 0x4B; validTail[20] = 0x05; validTail[21] = 0x06
        validTail[28] = 1; // totalEntries = 1
        validTail[30] = 10; // cdSize = 10
        validTail[34] = 8; // cdOffset = 8
        assertTrue(SafZipValidator.hasZipEocdSignature(validTail, 40L))

        val badBounds = validTail.copyOf()
        badBounds[34] = 30 // cdOffset > eocdFileOffset
        assertFalse(SafZipValidator.hasZipEocdSignature(badBounds, 40L))
    }

    @Test
    fun uploadRetrySkipsNonTransientAndRetries408And429() {
        assertFalse(SafUploadRetryHelper.isRetryableUploadException(FileNotFoundException("gone")))
        assertFalse(SafUploadRetryHelper.isRetryableUploadException(IOException("cancelled")))
        assertFalse(SafUploadRetryHelper.isRetryableUploadException(IOException("upload_http_403")))
        assertTrue(SafUploadRetryHelper.isRetryableUploadException(IOException("upload_http_408")))
        assertTrue(SafUploadRetryHelper.isRetryableUploadException(IOException("upload_http_429")))
        assertTrue(SafUploadRetryHelper.isRetryableUploadException(IOException("connection reset")))

        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(408))
        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(429))
        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(503))
        assertFalse(SafUploadRetryHelper.isRetryableHttpStatus(400))
        assertFalse(SafUploadRetryHelper.isRetryableHttpStatus(404))

        val low = SafUploadRetryHelper.computeJitteredBackoffMs(1, -0.25)
        val high = SafUploadRetryHelper.computeJitteredBackoffMs(1, 0.25)
        assertEquals(1500L, low)
        assertEquals(2500L, high)
    }

    @Test
    fun downloadRangeChecksOffsetAndHeaderless206() {
        val (chunk, total) = SafDownloadUtils.parseRangeHeaderValues("bytes 100-199/500", 100L, -1L, 100L, 206)
        assertEquals(100L, chunk)
        assertEquals(500L, total)

        val (_, headerless206Total) = SafDownloadUtils.parseRangeHeaderValues(null, 100L, -1L, 100L, 206)
        assertEquals(-1L, headerless206Total)

        var threw = false
        try {
            SafDownloadUtils.parseRangeHeaderValues("bytes 0-99/500", 100L, -1L, 100L, 206)
        } catch (_: IOException) {
            threw = true
        }
        assertTrue("expected mismatch offset on 206 to throw IOException", threw)

        assertTrue(SafDownloadUtils.isTruncatedUnknownSize(isZip = false, chunkExpected = -1L, expectedTotal = -1L))
        assertFalse(SafDownloadUtils.isTruncatedUnknownSize(isZip = true, chunkExpected = -1L, expectedTotal = -1L))
        assertFalse(SafDownloadUtils.isTruncatedUnknownSize(isZip = false, chunkExpected = 50L, expectedTotal = -1L))
    }

    @Test
    fun downloadRetryAfterAndMimeSanitization() {
        assertTrue(SafDownloadUtils.isRetryableDownloadHttpStatus(408))
        assertTrue(SafDownloadUtils.isRetryableDownloadHttpStatus(429))
        assertFalse(SafDownloadUtils.isRetryableDownloadHttpStatus(404))
        assertEquals(5000L, SafDownloadUtils.parseRetryAfterMs("5", 2000L))
        assertEquals(30_000L, SafDownloadUtils.parseRetryAfterMs("120", 2000L))
        assertEquals(2000L, SafDownloadUtils.parseRetryAfterMs(null, 2000L))
        assertEquals("application/octet-stream", SafUploadRetryHelper.sanitizeMimeType("\r\n\u0000"))
    }

    @Test
    fun sanitizeNameAndDisambiguatePreventCollisionsAndOverflow() {
        assertEquals("_CON.txt", SafFolderHelper.sanitizeName("CON.txt"))
        assertEquals("report.pdf", SafFolderHelper.sanitizeName("report.pdf...  "))
        val longName = "a".repeat(250) + ".zip"
        val sanitized = SafFolderHelper.sanitizeName(longName)
        assertTrue(sanitized.toByteArray(Charsets.UTF_8).size <= 220)
        assertTrue(sanitized.endsWith(".zip"))

        val used = mutableSetOf<String>()
        assertEquals("a_b.txt", SafTreeScanner.disambiguateName("a_b.txt", used))
        assertEquals("a_b_1.txt", SafTreeScanner.disambiguateName("a_b.txt", used))
        assertEquals("a_b_2.txt", SafTreeScanner.disambiguateName("a_b.txt", used))
    }

    @Test
    fun cancelQueuedUploadPreventsLaterExecution() {
        val jobId = "b17-queued-cancel"
        val entry = SafTransferRegistry.ActiveUpload()
        assertTrue(SafTransferRegistry.tryRegisterUpload(jobId, entry))
        assertTrue(SafTransferRegistry.cancelUpload(jobId))
        assertTrue(entry.cancelled)
        assertTrue(SafTransferRegistry.removeUpload(jobId, entry))
    }
}
