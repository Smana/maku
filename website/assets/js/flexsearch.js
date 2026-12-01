// Search functionality using FlexSearch (Maku override: supports multiple .hextra-search-wrapper instances such as navbar + 404).

// Change shortcut key to cmd+k on Mac, iPad or iPhone.
document.addEventListener("DOMContentLoaded", function () {
  if (/iPad|iPhone|Macintosh/.test(navigator.userAgent)) {
    // select the kbd element under the .hextra-search-wrapper class
    const keys = document.querySelectorAll(".hextra-search-wrapper kbd");
    keys.forEach(key => {
      key.innerHTML = '<span class="hx:text-xs">⌘</span>K';
    });
  }
});

// Render the search data as JSON.
// {{ $searchDataFile := printf "%s.search-data.json" .Language.Lang }}
// {{ $searchData := resources.Get "json/search-data.json" | resources.ExecuteAsTemplate $searchDataFile . }}
// {{ if hugo.IsProduction }}
//   {{ $searchData := $searchData | minify | fingerprint }}
// {{ end }}
// {{ $noResultsFound := (T "noResultsFound") | default "No results found." }}

(function () {
  const searchDataURL = '{{ $searchData.RelPermalink }}';
  const resultsFoundTemplate = '{{ (T "resultsFound") | default "%d results found" }}';

  let lastWrapper = null;
  let indexLoadPromise = null;

  const inputElements = document.querySelectorAll('.hextra-search-input');
  for (const el of inputElements) {
    el.addEventListener('focus', function (e) {
      lastWrapper = e.target.closest('.hextra-search-wrapper') || lastWrapper;
      init(e);
    });
    el.addEventListener('keyup', search);
    el.addEventListener('keydown', handleKeyDown);
    el.addEventListener('input', handleInputChange);
  }

  function setShortcutElementsOpacity(opacity, wrapper) {
    const els = wrapper
      ? wrapper.querySelectorAll('kbd')
      : document.querySelectorAll('.hextra-search-wrapper kbd');
    els.forEach(el => {
      el.style.opacity = opacity;
    });
  }

  function handleInputChange(e) {
    const wrapper = e.target.closest('.hextra-search-wrapper');
    if (wrapper) lastWrapper = wrapper;
    const opacity = e.target.value.length > 0 ? 0 : 100;
    setShortcutElementsOpacity(opacity, wrapper);
  }

  function getSearchElements(wrapper) {
    if (!wrapper) return null;
    return {
      wrapper,
      inputElement: wrapper.querySelector('.hextra-search-input'),
      resultsElement: wrapper.querySelector('.hextra-search-results')
    };
  }

  function isSearchWrapperVisible(wrapper) {
    if (!wrapper || wrapper.clientHeight <= 0) return false;
    const sidebar = wrapper.closest('.hextra-sidebar-container');
    if (sidebar) {
      const rect = sidebar.getBoundingClientRect();
      return (
        rect.width > 0 &&
        rect.height > 0 &&
        rect.bottom > 0 &&
        rect.top < window.innerHeight &&
        rect.right > 0 &&
        rect.left < window.innerWidth
      );
    }
    return true;
  }

  // Get the global shortcut target: navbar search if visible, else open sidebar search, else first visible wrapper.
  function getGlobalShortcutSearchElement() {
    const navWrapper = document.querySelector('.hextra-nav-container .hextra-search-wrapper');
    if (isSearchWrapperVisible(navWrapper)) {
      return getSearchElements(navWrapper);
    }
    const sidebarWrapper = document.querySelector('.hextra-sidebar-container .hextra-search-wrapper');
    if (isSearchWrapperVisible(sidebarWrapper)) {
      return getSearchElements(sidebarWrapper);
    }
    const visible = Array.from(document.querySelectorAll('.hextra-search-wrapper')).filter(isSearchWrapperVisible);
    return visible.length ? getSearchElements(visible[0]) : null;
  }

  // Get the search wrapper, input, and results elements for a given target/wrapper, or the primary visible wrapper.
  function getActiveSearchElement(targetOrWrapper) {
    let wrapper = null;
    if (targetOrWrapper) {
      if (targetOrWrapper.classList && targetOrWrapper.classList.contains('hextra-search-wrapper')) {
        wrapper = targetOrWrapper;
      } else if (typeof targetOrWrapper.closest === 'function') {
        wrapper = targetOrWrapper.closest('.hextra-search-wrapper');
      }
      if (wrapper && !isSearchWrapperVisible(wrapper)) {
        wrapper = null;
      }
    }
    if (!wrapper && lastWrapper && isSearchWrapperVisible(lastWrapper)) {
      wrapper = lastWrapper;
    }
    if (!wrapper) {
      const visible = Array.from(document.querySelectorAll('.hextra-search-wrapper')).filter(isSearchWrapperVisible);
      if (visible.length === 1) {
        wrapper = visible[0];
      } else if (visible.length > 1) {
        wrapper = visible.find(el => el.closest('.maku-404-search')) || visible[0];
      }
    }
    return getSearchElements(wrapper);
  }

  function blurSearchFocus(active) {
    if (!active) return;
    const activeEl = document.activeElement;
    if (activeEl && active.wrapper.contains(activeEl) && typeof activeEl.blur === 'function') {
      activeEl.blur();
    } else if (active.inputElement) {
      active.inputElement.blur();
    }
  }

  const INPUTS = ['input', 'select', 'button', 'textarea'];

  // Focus the search input when pressing ctrl+k/cmd+k or /.
  document.addEventListener('keydown', function (e) {
    const activeElement = document.activeElement;
    const tagName = activeElement && activeElement.tagName && activeElement.tagName.toLowerCase();

    if (
      e.key === '/' ||
      (e.key === 'k' &&
        (e.metaKey /* for Mac */ || /* for non-Mac */ e.ctrlKey))
    ) {
      if (
        !tagName ||
        INPUTS.includes(tagName) ||
        (activeElement && activeElement.isContentEditable)
      ) {
        return;
      }
      const shortcutTarget = getGlobalShortcutSearchElement();
      if (!shortcutTarget || !shortcutTarget.inputElement) return;
      if (shortcutTarget.inputElement === activeElement) return;
      e.preventDefault();
      shortcutTarget.inputElement.focus();
    } else if (e.key === 'Escape') {
      const active = getActiveSearchElement(e.target);
      if (!active || !active.inputElement) return;
      if (active.inputElement.value) {
        blurSearchFocus(active);
      }
    }
  });

  // Dismiss the search results when clicking outside any open search box.
  document.addEventListener('mousedown', function (e) {
    const wrappers = Array.from(document.querySelectorAll('.hextra-search-wrapper')).filter(isSearchWrapperVisible);
    wrappers.forEach(wrapper => {
      const inputElement = wrapper.querySelector('.hextra-search-input');
      const resultsElement = wrapper.querySelector('.hextra-search-results');
      if (!inputElement || !resultsElement) return;
      if (
        e.target !== inputElement &&
        e.target !== resultsElement &&
        !resultsElement.contains(e.target)
      ) {
        setShortcutElementsOpacity(100, wrapper);
        hideSearchResults(wrapper);
      }
    });
  });

  // Get the currently active result and its index.
  function getActiveResult(wrapper) {
    const active = getActiveSearchElement(wrapper);
    const resultsElement = active && active.resultsElement;
    if (!resultsElement) return { result: undefined, index: -1 };

    const result = resultsElement.querySelector('.hextra-search-active');
    if (!result) return { result: undefined, index: -1 };

    const index = parseInt(result.dataset.index, 10);
    return { result, index };
  }

  // Set the active result by index.
  function setActiveResult(index, wrapper) {
    const active = getActiveSearchElement(wrapper);
    const resultsElement = active && active.resultsElement;
    if (!resultsElement) return;

    const { result: activeResult } = getActiveResult(wrapper);
    activeResult && activeResult.classList.remove('hextra-search-active');
    const result = resultsElement.querySelector(`[data-index="${index}"]`);
    if (result) {
      result.classList.add('hextra-search-active');
      result.focus();
    }
  }

  // Get the number of search results from the DOM.
  function getResultsLength(wrapper) {
    const active = getActiveSearchElement(wrapper);
    const resultsElement = active && active.resultsElement;
    if (!resultsElement) return 0;
    return parseInt(resultsElement.dataset.count || '0', 10);
  }

  // Finish the search by hiding the results and clearing the input.
  function finishSearch(targetOrWrapper) {
    const active = getActiveSearchElement(targetOrWrapper);
    if (!active || !active.inputElement) return;
    hideSearchResults(active.wrapper);
    active.inputElement.value = '';
    blurSearchFocus(active);
  }

  function hideSearchResults(targetOrWrapper) {
    const active = getActiveSearchElement(targetOrWrapper);
    if (!active || !active.resultsElement) return;
    active.resultsElement.classList.add('hx:hidden');
  }

  // Handle keyboard events.
  function handleKeyDown(e) {
    const active = getActiveSearchElement(e.target);
    if (!active || !active.inputElement) return;
    const { wrapper, inputElement } = active;
    lastWrapper = wrapper;

    const resultsLength = getResultsLength(wrapper);
    const { result: activeResult, index: activeIndex } = getActiveResult(wrapper);

    switch (e.key) {
      case 'ArrowUp':
        e.preventDefault();
        if (activeIndex > 0) setActiveResult(activeIndex - 1, wrapper);
        break;
      case 'ArrowDown':
        e.preventDefault();
        if (activeIndex + 1 < resultsLength) setActiveResult(activeIndex + 1, wrapper);
        break;
      case 'Enter':
        e.preventDefault();
        if (activeResult) {
          activeResult.click();
        }
        finishSearch(wrapper);
        break;
      case 'Escape':
        e.preventDefault();
        hideSearchResults(wrapper);
        // Clear the input when pressing escape
        inputElement.value = '';
        inputElement.dispatchEvent(new Event('input'));
        // Remove focus from the input or active result inside the wrapper
        blurSearchFocus(active);
        break;
    }
  }

  // Initializes the search.
  function init(e) {
    e.target.removeEventListener('focus', init);
    preloadIndex().catch(() => {});
  }

  /**
   * Preloads the search index by fetching data and adding it to the FlexSearch index.
   * @returns {Promise<void>} A promise that resolves when the index is preloaded.
   */
  function preloadIndex() {
    if (window.pageIndex && window.sectionIndex) {
      return Promise.resolve();
    }
    if (indexLoadPromise) {
      return indexLoadPromise;
    }

    indexLoadPromise = (async () => {
      const tokenize = '{{- site.Params.search.flexsearch.tokenize | default  "forward" -}}';

      const regex = new RegExp(
        `[\u{4E00}-\u{9FFF}\u{3040}-\u{309F}\u{30A0}-\u{30FF}\u{AC00}-\u{D7A3}\u{3400}-\u{4DBF}\u{20000}-\u{2A6DF}\u{2A700}-\u{2B73F}\u{2B740}-\u{2B81F}\u{2B820}-\u{2CEAF}\u{2CEB0}-\u{2EBEF}\u{30000}-\u{3134F}\u{31350}-\u{323AF}\u{2EBF0}-\u{2EE5F}\u{F900}-\u{FAFF}\u{2F800}-\u{2FA1F}]|[0-9A-Za-zа-я\u00C0-\u017F\u0400-\u04FF\u0600-\u06FF\u0980-\u09FF\u1E00-\u1EFF\u0590-\u05FF]+`,
        'mug'
      );
      const encode = (str) => { return ('' + str).toLowerCase().match(regex) ?? []; };

      const nextPageIndex = new FlexSearch.Document({
        tokenize,
        encode,
        cache: 100,
        document: {
          id: 'id',
          store: ['title', 'crumb'],
          index: "content"
        }
      });

      const nextSectionIndex = new FlexSearch.Document({
        tokenize,
        encode,
        cache: 100,
        document: {
          id: 'id',
          store: ['title', 'content', 'url', 'display', 'crumb'],
          index: "content",
          tag: [{
            field: "pageId"
          }]
        }
      });

      const resp = await fetch(searchDataURL);
      const data = await resp.json();
      let pageId = 0;
      for (const route in data) {
        let pageContent = '';
        ++pageId;
        const urlParts = route.split('/').filter(x => x != "" && !x.startsWith('#'));

        let crumb = '';
        let searchUrl = '/';
        for (let i = 0; i < urlParts.length; i++) {
          const urlPart = urlParts[i];
          searchUrl += urlPart + '/'

          const crumbData = data[searchUrl];
          if (!crumbData) {
            console.debug('Excluded page', searchUrl, '- will not be included for search result breadcrumb for', route);
            continue;
          }

          let title = data[searchUrl].title;
          if (title == "_index") {
            title = urlPart.split("-").map(x => x).join(" ");
          }
          crumb += title;

          if (i < urlParts.length - 1) {
            crumb += ' > ';
          }
        }

        for (const heading in data[route].data) {
          const [hash, text] = heading.split('#');
          const url = route.trimEnd('/') + (hash ? '#' + hash : '');
          const title = text || data[route].title;

          const content = data[route].data[heading] || '';
          const paragraphs = content.split('\n').filter(Boolean);

          nextSectionIndex.add({
            id: url,
            url,
            title,
            crumb,
            pageId: `page_${pageId}`,
            content: title,
            ...(paragraphs[0] && { display: paragraphs[0] })
          });

          for (let i = 0; i < paragraphs.length; i++) {
            nextSectionIndex.add({
              id: `${url}_${i}`,
              url,
              title,
              crumb,
              pageId: `page_${pageId}`,
              content: paragraphs[i]
            });
          }

          pageContent += ` ${title} ${content}`;
        }

        nextPageIndex.add({
          id: pageId,
          title: data[route].title,
          crumb,
          content: pageContent
        });
      }

      window.pageIndex = nextPageIndex;
      window.sectionIndex = nextSectionIndex;
    })().catch((err) => {
      indexLoadPromise = null;
      throw err;
    });

    return indexLoadPromise;
  }

  /**
   * Performs a search based on the provided query and displays the results.
   * @param {Event} e - The event object.
   */
  async function search(e) {
    const active = getActiveSearchElement(e.target);
    if (!active || !active.resultsElement) return;
    const { wrapper, resultsElement } = active;
    lastWrapper = wrapper;

    const token = (wrapper._searchToken || 0) + 1;
    wrapper._searchToken = token;

    if (!e.target.value) {
      hideSearchResults(wrapper);
      return;
    }

    if (!(window.pageIndex && window.sectionIndex)) {
      try {
        await preloadIndex();
      } catch {
        return;
      }
      if (token !== wrapper._searchToken) return;
    }

    const query = e.target.value;
    if (!query) {
      hideSearchResults(wrapper);
      return;
    }

    while (resultsElement.firstChild) {
      resultsElement.removeChild(resultsElement.firstChild);
    }
    resultsElement.classList.remove('hx:hidden');

    // Configurable search limits with sensible defaults
    const maxPageResults = parseInt('{{- site.Params.search.flexsearch.maxPageResults | default 20 -}}', 10);
    const maxSectionResults = parseInt('{{- site.Params.search.flexsearch.maxSectionResults | default 10 -}}', 10);
    const pageResults = window.pageIndex.search(query, maxPageResults, { enrich: true, suggest: true })[0]?.result || [];

    const results = [];
    const pageTitleMatches = {};

    for (let i = 0; i < pageResults.length; i++) {
      const result = pageResults[i];
      pageTitleMatches[i] = 0;

      const sectionResults = window.sectionIndex.search(query,
        { enrich: true, suggest: true, tag: { 'pageId': `page_${result.id}` } })[0]?.result || [];
      let isFirstItemOfPage = true
      const occurred = {}

      const nResults = Math.min(sectionResults.length, maxSectionResults);
      for (let j = 0; j < nResults; j++) {
        const { doc } = sectionResults[j]
        const isMatchingTitle = doc.display !== undefined
        if (isMatchingTitle) {
          pageTitleMatches[i]++
        }
        const { url, title } = doc
        const content = doc.display || doc.content

        if (occurred[url + '@' + content]) continue
        occurred[url + '@' + content] = true
        results.push({
          _page_rk: i,
          _section_rk: j,
          route: url,
          prefix: isFirstItemOfPage ? result.doc.crumb : undefined,
          children: { title, content }
        })
        isFirstItemOfPage = false
      }
    }
    const sortedResults = results
      .sort((a, b) => {
        // Sort by number of matches in the title.
        if (a._page_rk === b._page_rk) {
          return a._section_rk - b._section_rk
        }
        if (pageTitleMatches[a._page_rk] !== pageTitleMatches[b._page_rk]) {
          return pageTitleMatches[b._page_rk] - pageTitleMatches[a._page_rk]
        }
        return a._page_rk - b._page_rk
      })
      .map(res => ({
        id: `${res._page_rk}_${res._section_rk}`,
        route: res.route,
        prefix: res.prefix,
        children: res.children
      }));
    displayResults(sortedResults, query, wrapper);
  }

  /**
   * Displays the search results on the page.
   *
   * @param {Array} results - The array of search results.
   * @param {string} query - The search query.
   * @param {HTMLElement} wrapper - The active search wrapper element.
   */
  function displayResults(results, query, wrapper) {
    const active = getActiveSearchElement(wrapper);
    if (!active || !active.resultsElement) return;
    const { resultsElement } = active;

    if (!results.length) {
      resultsElement.dataset.count = '0';
      resultsElement.innerHTML = `<span class="hextra-search-no-result">{{ $noResultsFound | safeHTML }}</span>`;
      const statusEl = active.wrapper.querySelector('.hextra-search-status');
      if (statusEl) {
        statusEl.textContent = '{{ $noResultsFound | safeHTML }}';
      }
      return;
    }

    // Append text with highlighted matches using safe text nodes.
    function appendHighlightedText(container, text, query) {
      if (!text) return;
      if (!query) {
        container.textContent = text;
        return;
      }

      const escapedQuery = query.replace(/[-\\^$*+?.()|[\]{}]/g, '\\$&');
      if (!escapedQuery) {
        container.textContent = text;
        return;
      }

      const regex = new RegExp(escapedQuery, 'gi');
      let lastIndex = 0;
      let match;
      while ((match = regex.exec(text)) !== null) {
        if (match.index > lastIndex) {
          container.appendChild(document.createTextNode(text.slice(lastIndex, match.index)));
        }
        const span = document.createElement('span');
        span.className = 'hextra-search-match';
        span.textContent = match[0];
        container.appendChild(span);
        lastIndex = match.index + match[0].length;
      }
      if (lastIndex < text.length) {
        container.appendChild(document.createTextNode(text.slice(lastIndex)));
      }
    }

    function handleMouseMove(e) {
      const target = e.target.closest('a');
      if (target) {
        const currentActive = resultsElement.querySelector('a.hextra-search-active');
        if (currentActive) {
          currentActive.classList.remove('hextra-search-active');
        }
        target.classList.add('hextra-search-active');
      }
    }

    const fragment = document.createDocumentFragment();
    for (let i = 0; i < results.length; i++) {
      const result = results[i];
      if (result.prefix) {
        const prefix = document.createElement('div');
        prefix.className = 'hextra-search-prefix';
        prefix.textContent = result.prefix;
        fragment.appendChild(prefix);
      }
      const li = document.createElement('li');
      const link = document.createElement('a');
      link.dataset.index = i;
      link.href = result.route;
      if (i === 0) {
        link.classList.add('hextra-search-active');
      }

      const title = document.createElement('div');
      title.className = 'hextra-search-title';
      appendHighlightedText(title, result.children.title, query);
      link.appendChild(title);

      if (result.children.content) {
        const excerpt = document.createElement('div');
        excerpt.className = 'hextra-search-excerpt';
        appendHighlightedText(excerpt, result.children.content, query);
        link.appendChild(excerpt);
      }

      li.appendChild(link);
      li.addEventListener('mousemove', handleMouseMove);
      li.addEventListener('keydown', handleKeyDown);
      link.addEventListener('click', function () { finishSearch(active.wrapper); });
      fragment.appendChild(li);
    }
    resultsElement.appendChild(fragment);
    resultsElement.dataset.count = results.length;

    // Announce results count to screen readers
    const statusEl = active.wrapper.querySelector('.hextra-search-status');
    if (statusEl) {
      statusEl.textContent = results.length > 0
        ? resultsFoundTemplate.replace('%d', results.length.toString())
        : '{{ $noResultsFound | safeHTML }}';
    }
  }
})();
