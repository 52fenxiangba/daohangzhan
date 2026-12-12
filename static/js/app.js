(function () {
  "use strict";

  // 1. 顶栏实时时钟
  var clkMonth = document.getElementById("clkMonth");
  var clkDay = document.getElementById("clkDay");
  var clkTime = document.getElementById("clkTime");
  var clkWeek = document.getElementById("clkWeek");
  var weeks = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

  function pad2(n) {
    return n < 10 ? "0" + n : String(n);
  }

  function tickClock() {
    if (!clkMonth) return;
    var now = new Date();
    clkMonth.textContent = pad2(now.getMonth() + 1);
    clkDay.textContent = pad2(now.getDate());
    clkTime.textContent = pad2(now.getHours()) + ":" + pad2(now.getMinutes()) + ":" + pad2(now.getSeconds());
    clkWeek.textContent = weeks[now.getDay()];
  }
  tickClock();
  setInterval(tickClock, 1000);

  // 2. 回到顶部按钮
  var backTopBtn = document.getElementById("backTopBtn");
  if (backTopBtn) {
    window.addEventListener("scroll", function () {
      if (window.scrollY > 240) {
        backTopBtn.classList.add("visible");
      } else {
        backTopBtn.classList.remove("visible");
      }
    });
    backTopBtn.addEventListener("click", function () {
      window.scrollTo({ top: 0, behavior: "smooth" });
    });
  }

  // 2.5 移动端横向频道栏自动定位当前高亮项
  if (window.innerWidth <= 720) {
    ["#type_list a.hover", ".update-side-nav a.hover"].forEach(function (sel) {
      var activeEl = document.querySelector(sel);
      if (activeEl && activeEl.scrollIntoView) {
        activeEl.scrollIntoView({ behavior: "auto", inline: "center", block: "nearest" });
      }
    });
  }

  // 3. 首页搜索引擎切换 & 热词填充
  var engineTabs = document.getElementById("searchEngineTabs");
  var searchInput = document.getElementById("heroSearchInput");
  var searchBtn = document.getElementById("heroSearchBtn");
  var hotKeywords = document.getElementById("hotKeywords");
  var heroForm = document.getElementById("heroSearchForm");
  var activeBaseURL = "https://www.baidu.com/s?ie=utf-8&wd=";
  var activeEngineKey = "baidu";

  function syncSearchHref() {
    if (!searchInput || !searchBtn) return;
    var kw = searchInput.value.trim();
    searchBtn.href = activeBaseURL + encodeURIComponent(kw);
    if (activeEngineKey === "site") {
      searchBtn.removeAttribute("target");
      searchBtn.textContent = "站内搜索";
    } else {
      searchBtn.setAttribute("target", "_blank");
      searchBtn.textContent = "搜索一下";
    }
  }

  if (engineTabs && searchInput && searchBtn) {
    engineTabs.addEventListener("click", function (e) {
      var btn = e.target.closest(".engine-tab");
      if (!btn) return;
      engineTabs.querySelectorAll(".engine-tab").forEach(function (el) {
        el.classList.remove("active");
      });
      btn.classList.add("active");
      activeBaseURL = btn.getAttribute("data-url") || activeBaseURL;
      activeEngineKey = btn.getAttribute("data-key") || "baidu";
      syncSearchHref();
    });

    searchInput.addEventListener("input", syncSearchHref);
    if (heroForm) {
      heroForm.addEventListener("submit", function (e) {
        e.preventDefault();
        syncSearchHref();
        if (activeEngineKey === "site") {
          window.location.href = searchBtn.href;
        } else {
          window.open(searchBtn.href, "_blank", "noopener,noreferrer");
        }
      });
    }
    if (hotKeywords) {
      hotKeywords.addEventListener("click", function (e) {
        var tag = e.target.closest(".hot-tag");
        if (!tag) return;
        searchInput.value = tag.getAttribute("data-kw") || "";
        syncSearchHref();
      });
    }
    syncSearchHref();
  }

  // 4. 验证码图片点击刷新
  var captchaImg = document.getElementById("captchaImg");
  if (captchaImg) {
    captchaImg.addEventListener("click", function () {
      captchaImg.src = "/captcha?t=" + Date.now();
    });
  }

  // 4.5 分类页多列瀑布流排版与滚动触底自动加载
  var catBigGrid = document.getElementById("catBigGrid");
  if (catBigGrid) {
    var flowSentinel = document.getElementById("flowSentinel");
    var flowSentinelText = document.getElementById("flowSentinelText");
    var allCards = Array.prototype.slice.call(catBigGrid.querySelectorAll(".cat-big-card"));
    var batch = parseInt(catBigGrid.getAttribute("data-batch"), 10) || 15;
    var shownCount = 0;
    for (var ci = 0; ci < allCards.length; ci++) {
      if (!allCards[ci].classList.contains("is-hidden-card")) {
        shownCount++;
      }
    }

    var columns = [];
    var currentCols = 0;
    var isLoading = false;
    var observer = null;

    function getColCount() {
      var w = window.innerWidth || document.documentElement.clientWidth || 1200;
      if (w <= 720) return 1;
      if (w <= 1100) return 2;
      return 3;
    }

    function createColumns(count) {
      catBigGrid.innerHTML = "";
      catBigGrid.classList.add("is-waterfall");
      columns = [];
      for (var c = 0; c < count; c++) {
        var col = document.createElement("div");
        col.className = "cat-waterfall-col";
        catBigGrid.appendChild(col);
        columns.push(col);
      }
      currentCols = count;
    }

    function appendToShortest(card) {
      if (!columns.length) return;
      var shortest = columns[0];
      var minH = shortest.offsetHeight;
      for (var c = 1; c < columns.length; c++) {
        var h = columns[c].offsetHeight;
        if (h < minH) {
          minH = h;
          shortest = columns[c];
        }
      }
      shortest.appendChild(card);
    }

    function layoutVisible() {
      var targetCols = getColCount();
      createColumns(targetCols);
      for (var i = 0; i < shownCount && i < allCards.length; i++) {
        allCards[i].classList.remove("is-hidden-card");
        appendToShortest(allCards[i]);
      }
    }

    function markDone() {
      if (flowSentinel) {
        flowSentinel.classList.add("is-done");
      }
      if (flowSentinelText) {
        flowSentinelText.textContent = "已展示全部 " + allCards.length + " 个站点 · 没有更多了";
      }
      if (observer) {
        observer.disconnect();
        observer = null;
      }
    }

    function checkSentinelInView() {
      if (!flowSentinel || isLoading || shownCount >= allCards.length) return;
      var rect = flowSentinel.getBoundingClientRect();
      var vh = window.innerHeight || document.documentElement.clientHeight || 800;
      if (rect.top <= vh + 240) {
        loadNextBatch();
      }
    }

    function loadNextBatch() {
      if (isLoading) return;
      if (shownCount >= allCards.length) {
        markDone();
        return;
      }
      isLoading = true;
      if (flowSentinelText) {
        flowSentinelText.textContent = "正在瀑布加载更多站点...";
      }
      setTimeout(function () {
        var nextEnd = Math.min(shownCount + batch, allCards.length);
        for (var i = shownCount; i < nextEnd; i++) {
          var card = allCards[i];
          card.classList.remove("is-hidden-card");
          card.classList.add("is-waterfall-enter");
          card.style.animationDelay = ((i - shownCount) * 25) + "ms";
          appendToShortest(card);
        }
        shownCount = nextEnd;
        isLoading = false;
        if (shownCount >= allCards.length) {
          markDone();
        } else {
          if (flowSentinelText) {
            flowSentinelText.textContent = "下滑自动瀑布加载更多（已显示 " + shownCount + " / 共 " + allCards.length + " 个）";
          }
          setTimeout(checkSentinelInView, 180);
        }
      }, 120);
    }

    if (allCards.length > 0) {
      layoutVisible();
    }

    if (flowSentinel && shownCount < allCards.length) {
      if ("IntersectionObserver" in window) {
        observer = new IntersectionObserver(function (entries) {
          for (var i = 0; i < entries.length; i++) {
            if (entries[i].isIntersecting) {
              loadNextBatch();
              break;
            }
          }
        }, { rootMargin: "260px 0px" });
        observer.observe(flowSentinel);
      }
      var scrollTick = false;
      window.addEventListener("scroll", function () {
        if (scrollTick) return;
        scrollTick = true;
        setTimeout(function () {
          scrollTick = false;
          checkSentinelInView();
        }, 120);
      }, { passive: true });
      flowSentinel.addEventListener("click", loadNextBatch);
      flowSentinel.addEventListener("keydown", function (e) {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          loadNextBatch();
        }
      });
    } else if (flowSentinel) {
      markDone();
    }

    var resizeTimer = null;
    window.addEventListener("resize", function () {
      clearTimeout(resizeTimer);
      resizeTimer = setTimeout(function () {
        var nextCols = getColCount();
        if (nextCols !== currentCols && allCards.length > 0) {
          layoutVisible();
        }
      }, 150);
    });
  }
})();

;(()=>{
 const track=(event,id,q='')=>navigator.sendBeacon?.('/api/events',new URLSearchParams({event,id,q}))
 const obs='IntersectionObserver' in window?new IntersectionObserver(items=>items.forEach(i=>{if(i.isIntersecting){track('impression',i.target.dataset.banner);obs.unobserve(i.target)}}),{threshold:0.5}):null
 document.querySelectorAll('[data-banner]').forEach(a=>{if(obs)obs.observe(a);else track('impression',a.dataset.banner);a.addEventListener('click',()=>track('ad',a.dataset.banner))})
 document.querySelector('#heroSearchBtn')?.addEventListener('click',()=>track('search',0,document.querySelector('#heroSearchInput').value))
})()
