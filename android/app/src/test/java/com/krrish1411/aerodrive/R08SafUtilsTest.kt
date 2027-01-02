package com.krrish1411.aerodrive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class R08SafUtilsTest {

    @Test
    fun parseRetryAfterMsGuardsAgainstLongOverflow() {
        assertEquals(30_000L, SafDownloadUtils.parseRetryAfterMs("9223372036855", 1_500L))
        assertEquals(30_000L, SafDownloadUtils.parseRetryAfterMs(Long.MAX_VALUE.toString(), 1_500L))
        assertEquals(5_000L, SafDownloadUtils.parseRetryAfterMs("5", 1_500L))
        assertEquals(1_500L, SafDownloadUtils.parseRetryAfterMs("0", 1_500L))
        assertEquals(1_500L, SafDownloadUtils.parseRetryAfterMs("-10", 1_500L))
        assertEquals(1_500L, SafDownloadUtils.parseRetryAfterMs("not-a-number", 1_500L))
    }

    @Test
    fun appendDuplicateSuffixClampsLongExtensionUtf8Bytes() {
        val longExt = "." + "x".repeat(250)
        val out = SafDownloadUtils.appendDuplicateSuffix("file$longExt", 12)
        assertTrue(out.toByteArray(Charsets.UTF_8).size <= 220)
        assertTrue(out.endsWith("_12"))
    }

    @Test
    fun uploadRetryHelperRecognizes408And429AsRetryable() {
        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(408))
        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(429))
        assertTrue(SafUploadRetryHelper.isRetryableHttpStatus(503))
        assertFalse(SafUploadRetryHelper.isRetryableHttpStatus(400))
        assertTrue(SafUploadRetryHelper.isRetryableUploadException(IOException("zip_upload_http_408")))
        assertTrue(SafUploadRetryHelper.isRetryableUploadException(IOException("zip_upload_http_429")))
        assertFalse(SafUploadRetryHelper.isRetryableUploadException(IOException("zip_upload_http_403")))
    }
}
