package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Shelf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the shelves pane keeps of a FeedPage's shelves (BrowsePanes.ShelvesFeed). */
class TrackShelvesTest {
    private val card = MediaCard(source = Mode.HONGGUO, id = "s1", title = "剧", aspect = dev.margbug.mydouyin.tv.core.Aspect.POSTER)
    private val track = ChannelTab("track", "追剧", ChannelKind.MINE)
    private val discover = ChannelTab("discover", "发现", ChannelKind.SHELVES)

    @Test fun trackKeepsItsLabeledShelvesEvenWhenEmpty() {
        // 追剧's 我的追剧/最近观看 start empty on a fresh device: the tabs
        // the Windows build always shows stay, so the channel is not a
        // blank page (#170).
        val page = FeedPage(shelves = listOf(
            Shelf("favorites", "我的追剧", dev.margbug.mydouyin.tv.core.Aspect.POSTER),
            Shelf("recent", "最近观看", dev.margbug.mydouyin.tv.core.Aspect.POSTER),
        ))
        val shelves = visibleShelves(page, track, continueRow = emptyList(), horizontal = false)
        assertEquals(listOf("favorites", "recent"), shelves.map { it.id })
    }

    @Test fun trackShelvesDropEmptyRowsOnceFilledShelvesExistAlongside() {
        // An entry in one shelf leaves the other's header visible; both
        // keep their titles.
        val page = FeedPage(shelves = listOf(
            Shelf("favorites", "我的追剧", dev.margbug.mydouyin.tv.core.Aspect.POSTER, items = listOf(card)),
            Shelf("recent", "最近观看", dev.margbug.mydouyin.tv.core.Aspect.POSTER),
        ))
        val shelves = visibleShelves(page, track, continueRow = emptyList(), horizontal = false)
        assertEquals(listOf("favorites", "recent"), shelves.map { it.id })
        assertEquals(1, shelves.first().items.size)
    }

    @Test fun otherChannelsStillHideEmptyShelves() {
        // 发现's per-source shelves come and go; an empty one has nothing
        // to show, as before.
        val page = FeedPage(shelves = listOf(
            Shelf("hot", "热门", dev.margbug.mydouyin.tv.core.Aspect.POSTER),
            Shelf("full", "有货", dev.margbug.mydouyin.tv.core.Aspect.POSTER, items = listOf(card)),
        ))
        val shelves = visibleShelves(page, discover, continueRow = emptyList(), horizontal = false)
        assertEquals(listOf("full"), shelves.map { it.id })
    }

    @Test fun trackShowsAllRowForDirectItems() {
        // A 追剧 page that carries plain items (not shelves) still gets its
        // 全部 row, as any other channel does.
        val page = FeedPage(items = listOf(card, card.copy(id = "s2")))
        val shelves = visibleShelves(page, track, continueRow = emptyList(), horizontal = false)
        assertEquals(listOf("all"), shelves.map { it.id })
        assertTrue(shelves.single().items.size == 2)
    }
}
