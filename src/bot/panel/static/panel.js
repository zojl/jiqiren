document.addEventListener("toggle", function (event) {
  if (!event.target.matches(".nav-burger") || !event.target.open) {
    return;
  }

  document.querySelectorAll(".nav-burger[open]").forEach(function (other) {
    if (other !== event.target) {
      other.open = false;
    }
  });
}, true);

document.addEventListener("click", function (event) {
  document.querySelectorAll(".nav-burger[open]").forEach(function (burger) {
    if (!burger.contains(event.target)) {
      burger.open = false;
    }
  });
});

function showErrorPopup(message) {
  var dialog = document.getElementById("error-popup");
  dialog.querySelector(".popup-message").textContent = message;
  dialog.showModal();
}

document.addEventListener("click", function (event) {
  if (event.target.matches(".popup-close")) {
    event.target.closest("dialog").close();
  }
});

document.addEventListener("toggle", function (event) {
  if (!event.target.matches(".target-picker") || !event.target.open) {
    return;
  }

  document.querySelectorAll(".target-picker[open]").forEach(function (other) {
    if (other !== event.target) {
      other.open = false;
    }
  });
}, true);

document.addEventListener("click", function (event) {
  document.querySelectorAll(".target-picker[open]").forEach(function (picker) {
    if (!picker.contains(event.target)) {
      picker.open = false;
    }
  });
});

document.addEventListener("click", function (event) {
  var button = event.target.closest(".target-option");
  if (!button) {
    return;
  }

  var picker = button.closest(".target-picker");
  var summary = picker.querySelector("summary");
  var body = new URLSearchParams({ scope: picker.dataset.scope, target: button.dataset.value });
  if (picker.dataset.squadId) {
    body.set("squad_id", picker.dataset.squadId);
  }

  fetch("/panel/target", { method: "POST", body: body, credentials: "same-origin" })
    .then(function (response) {
      if (!response.ok) {
        return response.text().then(function (text) { showErrorPopup(text); });
      }

      summary.textContent = button.dataset.targetIcon;
      picker.querySelectorAll(".target-option").forEach(function (option) {
        option.classList.toggle("selected", option === button);
      });
    })
    .catch(function () {
      showErrorPopup("Сетевая ошибка");
    })
    .finally(function () {
      picker.open = false;
    });
});

// Target plan form — "recurring" fields (end date) only make sense once the
// "повторяется" radio is picked, so they're hidden until then.
document.addEventListener("change", function (event) {
  if (!event.target.matches(".target-plan-form input[name='type']")) {
    return;
  }

  var form = event.target.closest("form");
  var recurringFields = form.querySelector("[data-type-fields='recurring']");
  if (recurringFields) {
    recurringFields.hidden = event.target.value !== "recurring";
  }
});

// Target plan "+" buttons open the new-target form in a modal instead of
// navigating away. The link keeps its href as a no-JS fallback; with JS the
// form fragment (?popup=1) is fetched into #target-plan-popup, submitted via
// fetch so a validation error shows inside the dialog without losing what
// was typed, and on success the current page reloads to show the new card.
(function () {
  var dialog = document.getElementById("target-plan-popup");
  if (!dialog) {
    return;
  }

  function popupUrl(href) {
    var url = new URL(href, window.location.href);
    url.searchParams.set("popup", "1");
    return url.toString();
  }

  document.addEventListener("click", function (event) {
    var trigger = event.target.closest("[data-target-plan-popup]");
    if (!trigger || event.ctrlKey || event.metaKey || event.shiftKey || event.button !== 0) {
      return;
    }

    event.preventDefault();

    fetch(popupUrl(trigger.href), { credentials: "same-origin" })
      .then(function (response) {
        return response.text().then(function (text) {
          if (!response.ok) {
            throw new Error(text || "Не удалось открыть форму");
          }
          return text;
        });
      })
      .then(function (html) {
        dialog.innerHTML = html;
        dialog.showModal();
        var first = dialog.querySelector("select, input");
        if (first) {
          first.focus();
        }
      })
      .catch(function (error) {
        showErrorPopup(error.message === "Failed to fetch" ? "Сетевая ошибка" : error.message);
      });
  });

  dialog.addEventListener("click", function (event) {
    // A click landing on the <dialog> element itself (not its content) is
    // a click on the backdrop.
    if (event.target === dialog || event.target.closest(".popup-dismiss")) {
      dialog.close();
    }
  });

  dialog.addEventListener("close", function () {
    dialog.innerHTML = "";
  });

  dialog.addEventListener("submit", function (event) {
    var form = event.target.closest(".target-plan-form");
    if (!form) {
      return;
    }

    event.preventDefault();

    var errorField = form.querySelector(".target-plan-form-error");
    var submit = form.querySelector("button[type='submit']");
    errorField.hidden = true;
    submit.disabled = true;

    fetch(form.action, {
      method: "POST",
      body: new URLSearchParams(new FormData(form)),
      credentials: "same-origin",
    })
      .then(function (response) {
        if (response.ok) {
          window.location.reload();
          return;
        }

        return response.text().then(function (text) {
          errorField.textContent = text.trim() || "Не удалось сохранить";
          errorField.hidden = false;
          submit.disabled = false;
        });
      })
      .catch(function () {
        errorField.textContent = "Сетевая ошибка";
        errorField.hidden = false;
        submit.disabled = false;
      });
  });
})();

// MSK is read as a fixed UTC+3 offset straight off the epoch, matching the
// backend's treatment of Moscow time (no DST since 2014) rather than
// whatever timezone the browser happens to be in.
function pad2(n) {
  return (n < 10 ? "0" : "") + n;
}

function mskHour(ms) {
  return (new Date(ms).getUTCHours() + 3) % 24;
}

function mskTimeLabel(ms) {
  var d = new Date(ms);
  return pad2(mskHour(ms)) + ":" + pad2(d.getUTCMinutes());
}

// Budget page — "live" block: seeded server-side from the last known
// snapshot, then (only while viewing today) refreshed from the actual-data
// handle once on load and again on every click of its refresh button.
(function () {
  var block = document.querySelector("[data-budget-live]");
  if (!block) {
    return;
  }

  function updateDiff(field, baseAttr, liveValue) {
    var diffField = block.querySelector('[data-field="' + field + '"]');
    if (!diffField || block.getAttribute("data-has-diff-base") !== "true") {
      return;
    }

    var base = parseInt(block.getAttribute(baseAttr), 10) || 0;
    var diff = liveValue - base;
    diffField.textContent = "(" + (diff >= 0 ? "+" : "") + diff + ")";
  }

  function applyActual(data) {
    if (data.error) {
      return;
    }

    block.querySelector('[data-field="budget"]').textContent = data.budget;
    block.querySelector('[data-field="incomeToday"]').textContent = data.incomeToday;
    block.querySelector('[data-field="incomeTotal"]').textContent = data.incomeTotal;
    block.querySelector('[data-field="contributionsToday"]').textContent = data.contributionsToday;
    block.querySelector('[data-field="contributionsTotal"]').textContent = data.contributionsTotal;

    updateDiff("incomeDiff", "data-income-diff-base", data.incomeToday);
    updateDiff("contributionsDiff", "data-contributions-diff-base", data.contributionsToday);

    var updatedAtField = block.querySelector('[data-field="updatedAt"]');
    if (updatedAtField) {
      updatedAtField.textContent = mskTimeLabel(Date.now()) + " МСК";
    }
  }

  function refreshActual() {
    var url = block.getAttribute("data-actual-url");
    fetch(url, { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(applyActual)
      .catch(function () {});
  }

  var refreshButton = block.querySelector(".budget-refresh");
  if (refreshButton) {
    refreshButton.addEventListener("click", refreshActual);
  }

  if (block.getAttribute("data-live") === "true") {
    refreshActual();
  }
})();

// Budget page — chart block: fetches the fixed 24h window of snapshots and
// draws a plain inline SVG line chart (no charting library in this project).
// The x-axis always spans the full window regardless of how many points
// exist yet; the y-axis auto-scales to whichever series are toggled on.
// Hour labels and the tooltip's time both read MSK as UTC+3 directly off
// the epoch, matching the backend's fixed-offset treatment of Moscow time
// (no DST since 2014) rather than the browser's local timezone.
(function () {
  var block = document.querySelector(".budget-chart-block");
  if (!block) {
    return;
  }

  var legend = block.querySelector(".budget-chart-legend");
  var svg = block.querySelector(".budget-chart-svg");
  var tooltip = block.querySelector(".budget-chart-tooltip");
  var canvas = block.querySelector(".budget-chart-canvas");
  var updatedAtLabel = block.querySelector(".budget-chart-updated-at");

  // The series' own hues are a fixed pair of palettes (not per-scheme) picked
  // for contrast against a light vs. a dark page background — the bright
  // night set goes washed-out and unreadable on a light/day background,
  // so pick by the mode actually in effect (resolving "auto" the same way
  // the CSS does) rather than one fixed palette for every mode.
  function isDarkMode() {
    var mode = document.documentElement.getAttribute("data-mode");
    if (mode === "night") {
      return true;
    }

    if (mode === "day") {
      return false;
    }

    return !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
  }

  var seriesColors = isDarkMode()
    ? { incomeToday: "#39ff8f", contributionsToday: "#e8c547", budget: "#5f8fff", incomeTotal: "#ff7a5f", contributionsTotal: "#ff5fe0" }
    : { incomeToday: "#1f8a46", contributionsToday: "#a9791a", budget: "#2452b8", incomeTotal: "#b8391f", contributionsTotal: "#b8318f" };

  var SERIES = [
    { key: "incomeToday", label: "доход за день", color: seriesColors.incomeToday, on: true },
    { key: "contributionsToday", label: "донат за день", color: seriesColors.contributionsToday, on: true },
    { key: "budget", label: "бюджет", color: seriesColors.budget, on: false },
    { key: "incomeTotal", label: "доход всего", color: seriesColors.incomeTotal, on: false },
    { key: "contributionsTotal", label: "донат всего", color: seriesColors.contributionsTotal, on: false }
  ];

  // Structural lines (gridlines/guides) use currentColor off the inherited
  // --fg so they stay legible under any scheme/mode automatically; the
  // background-colored ring around hover dots and the error text need the
  // theme's actual resolved colors, read once from the live CSS variables.
  var themeStyle = getComputedStyle(document.documentElement);
  var themeBg = (themeStyle.getPropertyValue("--bg") || "#0a0d0a").trim();
  var themeDanger = (themeStyle.getPropertyValue("--danger") || "#ff5f5f").trim();

  function buildLegend() {
    SERIES.forEach(function (series) {
      var label = document.createElement("label");

      var checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.checked = series.on;
      checkbox.addEventListener("change", function () {
        series.on = checkbox.checked;
        render();
      });

      var swatch = document.createElement("span");
      swatch.className = "swatch";
      swatch.style.background = series.color;

      label.appendChild(checkbox);
      label.appendChild(swatch);
      label.appendChild(document.createTextNode(series.label));
      legend.appendChild(label);
    });
  }

  var width = 760;
  var height = 280;
  var padding = { top: 10, right: 10, bottom: 28, left: 54 };
  var plotWidth = width - padding.left - padding.right;
  var plotHeight = height - padding.top - padding.bottom;

  var data = null;
  var points = [];
  var activeSeries = [];
  var scaleX = null;
  var scaleY = null;

  function render() {
    if (!data || !data.points) {
      return;
    }

    var from = new Date(data.from).getTime();
    var to = new Date(data.to).getTime();
    activeSeries = SERIES.filter(function (series) { return series.on; });

    points = data.points.map(function (point) {
      return { t: new Date(point.capturedAt).getTime(), kind: point.kind, raw: point };
    });

    var values = [];
    points.forEach(function (point) {
      activeSeries.forEach(function (series) {
        values.push(point.raw[series.key]);
      });
    });

    var minValue = 0;
    var maxValue = values.length ? Math.max.apply(null, values) : 1;
    if (maxValue === minValue) {
      maxValue = minValue + 1;
    }

    scaleX = function (t) {
      return padding.left + (t - from) / (to - from) * plotWidth;
    };
    scaleY = function (value) {
      return height - padding.bottom - (value - minValue) / (maxValue - minValue) * plotHeight;
    };

    var parts = [];

    parts.push('<line x1="' + padding.left + '" y1="' + (height - padding.bottom) + '" x2="' + (width - padding.right) + '" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.3" />');

    var yTicks = 4;
    for (var i = 0; i <= yTicks; i++) {
      var value = minValue + (maxValue - minValue) * i / yTicks;
      var yy = scaleY(value);
      parts.push('<line x1="' + padding.left + '" y1="' + yy + '" x2="' + (width - padding.right) + '" y2="' + yy + '" stroke="currentColor" opacity="0.2" stroke-dasharray="2,3" />');
      parts.push('<text x="' + (padding.left - 8) + '" y="' + yy + '" text-anchor="end" dominant-baseline="middle" font-size="11" fill="currentColor" opacity="0.6">' + Math.round(value) + "</text>");
    }

    var hourMs = 60 * 60 * 1000;
    var stepMs = 3 * hourMs;
    for (var t = Math.ceil(from / stepMs) * stepMs; t <= to; t += stepMs) {
      var xx = scaleX(t);
      parts.push('<text x="' + xx + '" y="' + (height - padding.bottom + 16) + '" text-anchor="middle" font-size="11" fill="currentColor" opacity="0.6">' + pad2(mskHour(t)) + ":00</text>");
    }

    activeSeries.forEach(function (series) {
      var coords = points.map(function (point) {
        return scaleX(point.t) + "," + scaleY(point.raw[series.key]);
      });
      parts.push('<polyline points="' + coords.join(" ") + '" fill="none" stroke="' + series.color + '" stroke-width="2" />');

      points.forEach(function (point) {
        if (point.kind === "interval") {
          return;
        }
        parts.push('<circle cx="' + scaleX(point.t) + '" cy="' + scaleY(point.raw[series.key]) + '" r="3" fill="' + series.color + '" />');
      });
    });

    parts.push('<g class="hover-guide" style="display:none"><line class="hover-line" x1="0" y1="' + padding.top + '" x2="0" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.5" stroke-dasharray="3,3" />' +
      activeSeries.map(function (series) {
        return '<circle class="hover-dot" data-key="' + series.key + '" r="4" fill="' + series.color + '" stroke="' + themeBg + '" stroke-width="1.5" />';
      }).join("") + "</g>");

    parts.push('<rect class="hover-capture" x="' + padding.left + '" y="' + padding.top + '" width="' + plotWidth + '" height="' + plotHeight + '" fill="transparent" />');

    svg.innerHTML = parts.join("");
    wireHover();
  }

  function findNearest(targetT) {
    if (!points.length) {
      return null;
    }

    var nearest = points[0];
    var bestDiff = Math.abs(points[0].t - targetT);
    for (var i = 1; i < points.length; i++) {
      var diff = Math.abs(points[i].t - targetT);
      if (diff < bestDiff) {
        bestDiff = diff;
        nearest = points[i];
      }
    }

    return nearest;
  }

  function wireHover() {
    var capture = svg.querySelector(".hover-capture");
    if (!capture) {
      return;
    }

    capture.addEventListener("mousemove", onHover);
    capture.addEventListener("mouseleave", onLeave);
  }

  function onHover(event) {
    var point = svg.createSVGPoint();
    point.x = event.clientX;
    point.y = event.clientY;

    var ctm = svg.getScreenCTM();
    if (!ctm) {
      return;
    }

    var local = point.matrixTransform(ctm.inverse());
    var from = new Date(data.from).getTime();
    var to = new Date(data.to).getTime();
    var targetT = from + (local.x - padding.left) / plotWidth * (to - from);

    var nearest = findNearest(targetT);
    if (!nearest) {
      return;
    }

    var guide = svg.querySelector(".hover-guide");
    guide.style.display = "";
    guide.querySelector(".hover-line").setAttribute("x1", scaleX(nearest.t));
    guide.querySelector(".hover-line").setAttribute("x2", scaleX(nearest.t));
    guide.querySelectorAll(".hover-dot").forEach(function (dot) {
      dot.setAttribute("cx", scaleX(nearest.t));
      dot.setAttribute("cy", scaleY(nearest.raw[dot.getAttribute("data-key")]));
    });

    var rows = activeSeries.map(function (series) {
      return '<div class="budget-chart-tooltip-row"><span class="swatch" style="background:' + series.color + '"></span>' + series.label + ": " + nearest.raw[series.key] + "</div>";
    }).join("");
    tooltip.innerHTML = '<div class="budget-chart-tooltip-time">' + mskTimeLabel(nearest.t) + "</div>" + rows;
    tooltip.hidden = false;

    var canvasRect = canvas.getBoundingClientRect();
    var left = event.clientX - canvasRect.left + 12;
    var top = event.clientY - canvasRect.top - 10;
    if (left + tooltip.offsetWidth > canvasRect.width) {
      left = event.clientX - canvasRect.left - tooltip.offsetWidth - 12;
    }
    tooltip.style.left = left + "px";
    tooltip.style.top = top + "px";
  }

  function onLeave() {
    var guide = svg.querySelector(".hover-guide");
    if (guide) {
      guide.style.display = "none";
    }
    tooltip.hidden = true;
  }

  function load() {
    fetch(block.getAttribute("data-chart-url"), { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.error) {
          svg.innerHTML = '<text x="' + (width / 2) + '" y="' + (height / 2) + '" text-anchor="middle" fill="' + themeDanger + '">' + json.error + "</text>";
          return;
        }

        data = json;
        render();

        if (updatedAtLabel) {
          if (data.points.length) {
            var lastPoint = data.points[data.points.length - 1];
            updatedAtLabel.textContent = mskTimeLabel(new Date(lastPoint.capturedAt).getTime()) + " МСК";
          } else {
            updatedAtLabel.textContent = "";
          }
        }
      })
      .catch(function () {
        svg.innerHTML = '<text x="' + (width / 2) + '" y="' + (height / 2) + '" text-anchor="middle" fill="' + themeDanger + '">не удалось загрузить график</text>';
      });
  }

  var refreshButton = block.querySelector(".budget-chart-refresh");
  if (refreshButton) {
    refreshButton.addEventListener("click", load);
  }

  buildLegend();
  load();
})();

// "Мой профиль" — experience growth chart: one series (total experience,
// already flattened across prestiges server-side), drawn as an inline SVG
// the same way as the budget chart. The y-axis spans the data's own
// min..max rather than starting at zero — growth over a year is small
// next to the absolute total, and would otherwise look flat.
(function () {
  var block = document.querySelector(".exp-chart-block");
  if (!block) {
    return;
  }

  var svg = block.querySelector(".budget-chart-svg");
  var tooltip = block.querySelector(".budget-chart-tooltip");
  var canvas = block.querySelector(".budget-chart-canvas");

  var themeStyle = getComputedStyle(document.documentElement);
  var themeBg = (themeStyle.getPropertyValue("--bg") || "#0a0d0a").trim();
  var themeAccent = (themeStyle.getPropertyValue("--accent") || "#39ff8f").trim();
  var themeDanger = (themeStyle.getPropertyValue("--danger") || "#ff5f5f").trim();

  var width = 760;
  var height = 280;
  var padding = { top: 10, right: 10, bottom: 28, left: 64 };
  var plotWidth = width - padding.left - padding.right;
  var plotHeight = height - padding.bottom - padding.top;
  var mskOffsetMs = 3 * 60 * 60 * 1000;
  var dayMs = 24 * 60 * 60 * 1000;

  var points = [];
  var from = 0;
  var to = 0;
  var scaleX = null;
  var scaleY = null;

  function message(text, color) {
    svg.innerHTML = '<text x="' + (width / 2) + '" y="' + (height / 2) + '" text-anchor="middle" fill="' + color + '" opacity="0.8">' + text + "</text>";
  }

  // Same MSK-as-UTC+3 treatment as the rest of the panel.
  function mskDate(ms) {
    return new Date(ms + mskOffsetMs);
  }

  function dateLabel(ms, withYear) {
    var d = mskDate(ms);
    var label = pad2(d.getUTCDate()) + "." + pad2(d.getUTCMonth() + 1);
    return withYear ? label + "." + String(d.getUTCFullYear()).slice(2) : label;
  }

  function fullDateLabel(ms) {
    var d = mskDate(ms);
    return pad2(d.getUTCDate()) + "." + pad2(d.getUTCMonth() + 1) + "." + d.getUTCFullYear() + " " + mskTimeLabel(ms);
  }

  function grouped(n) {
    return String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, "\u00a0");
  }

  function compact(n) {
    var abs = Math.abs(n);
    if (abs >= 1e9) {
      return (n / 1e9).toFixed(abs >= 1e10 ? 0 : 1) + "B";
    }
    if (abs >= 1e6) {
      return (n / 1e6).toFixed(abs >= 1e7 ? 0 : 1) + "M";
    }
    if (abs >= 1e3) {
      return (n / 1e3).toFixed(abs >= 1e4 ? 0 : 1) + "k";
    }
    return String(Math.round(n));
  }

  function levelLabel(point) {
    return point.level + (point.prestige ? "💎" + point.prestige : "") + " ур.";
  }

  function render() {
    if (!points.length) {
      message("пока нет данных", "currentColor");
      return;
    }

    // A single point (or several within moments of each other) would
    // collapse the axis to zero width — pad it to at least a day.
    var spanFrom = from;
    var spanTo = to;
    if (spanTo - spanFrom < dayMs) {
      spanFrom = spanTo - dayMs;
    }

    var values = points.map(function (point) { return point.total; });
    var minValue = Math.min.apply(null, values);
    var maxValue = Math.max.apply(null, values);
    var margin = (maxValue - minValue) * 0.05 || Math.max(1, maxValue * 0.01);
    minValue = Math.max(0, minValue - margin);
    maxValue = maxValue + margin;

    scaleX = function (t) {
      return padding.left + (t - spanFrom) / (spanTo - spanFrom) * plotWidth;
    };
    scaleY = function (value) {
      return height - padding.bottom - (value - minValue) / (maxValue - minValue) * plotHeight;
    };

    var parts = [];
    parts.push('<line x1="' + padding.left + '" y1="' + (height - padding.bottom) + '" x2="' + (width - padding.right) + '" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.3" />');

    var yTicks = 4;
    for (var i = 0; i <= yTicks; i++) {
      var value = minValue + (maxValue - minValue) * i / yTicks;
      var yy = scaleY(value);
      parts.push('<line x1="' + padding.left + '" y1="' + yy + '" x2="' + (width - padding.right) + '" y2="' + yy + '" stroke="currentColor" opacity="0.2" stroke-dasharray="2,3" />');
      parts.push('<text x="' + (padding.left - 8) + '" y="' + yy + '" text-anchor="end" dominant-baseline="middle" font-size="11" fill="currentColor" opacity="0.6">' + compact(value) + "</text>");
    }

    var withYear = spanTo - spanFrom > 180 * dayMs;
    var xTicks = 6;
    for (var j = 0; j <= xTicks; j++) {
      var t = spanFrom + (spanTo - spanFrom) * j / xTicks;
      var anchor = j === 0 ? "start" : (j === xTicks ? "end" : "middle");
      parts.push('<text x="' + scaleX(t) + '" y="' + (height - padding.bottom + 16) + '" text-anchor="' + anchor + '" font-size="11" fill="currentColor" opacity="0.6">' + dateLabel(t, withYear) + "</text>");
    }

    var coords = points.map(function (point) {
      return scaleX(point.t) + "," + scaleY(point.total);
    });
    parts.push('<polyline points="' + coords.join(" ") + '" fill="none" stroke="' + themeAccent + '" stroke-width="2" />');

    if (points.length <= 60) {
      points.forEach(function (point) {
        parts.push('<circle cx="' + scaleX(point.t) + '" cy="' + scaleY(point.total) + '" r="2.5" fill="' + themeAccent + '" />');
      });
    }

    parts.push('<g class="hover-guide" style="display:none"><line class="hover-line" x1="0" y1="' + padding.top + '" x2="0" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.5" stroke-dasharray="3,3" />' +
      '<circle class="hover-dot" r="4" fill="' + themeAccent + '" stroke="' + themeBg + '" stroke-width="1.5" /></g>');
    parts.push('<rect class="hover-capture" x="' + padding.left + '" y="' + padding.top + '" width="' + plotWidth + '" height="' + plotHeight + '" fill="transparent" />');

    svg.innerHTML = parts.join("");

    var capture = svg.querySelector(".hover-capture");
    capture.addEventListener("mousemove", function (event) { onHover(event, spanFrom, spanTo); });
    capture.addEventListener("mouseleave", onLeave);
  }

  function onHover(event, spanFrom, spanTo) {
    var svgPoint = svg.createSVGPoint();
    svgPoint.x = event.clientX;
    svgPoint.y = event.clientY;

    var ctm = svg.getScreenCTM();
    if (!ctm) {
      return;
    }

    var local = svgPoint.matrixTransform(ctm.inverse());
    var targetT = spanFrom + (local.x - padding.left) / plotWidth * (spanTo - spanFrom);

    var nearest = points[0];
    for (var i = 1; i < points.length; i++) {
      if (Math.abs(points[i].t - targetT) < Math.abs(nearest.t - targetT)) {
        nearest = points[i];
      }
    }

    var guide = svg.querySelector(".hover-guide");
    guide.style.display = "";
    var line = guide.querySelector(".hover-line");
    line.setAttribute("x1", scaleX(nearest.t));
    line.setAttribute("x2", scaleX(nearest.t));
    var dot = guide.querySelector(".hover-dot");
    dot.setAttribute("cx", scaleX(nearest.t));
    dot.setAttribute("cy", scaleY(nearest.total));

    tooltip.innerHTML = '<div class="budget-chart-tooltip-time">' + fullDateLabel(nearest.t) + " МСК</div>" +
      '<div class="budget-chart-tooltip-row">' + levelLabel(nearest) + "</div>" +
      '<div class="budget-chart-tooltip-row">💡 ' + grouped(nearest.total) + "</div>";
    tooltip.hidden = false;

    var canvasRect = canvas.getBoundingClientRect();
    var left = event.clientX - canvasRect.left + 12;
    var top = event.clientY - canvasRect.top - 10;
    if (left + tooltip.offsetWidth > canvasRect.width) {
      left = event.clientX - canvasRect.left - tooltip.offsetWidth - 12;
    }
    tooltip.style.left = left + "px";
    tooltip.style.top = top + "px";
  }

  function onLeave() {
    var guide = svg.querySelector(".hover-guide");
    if (guide) {
      guide.style.display = "none";
    }
    tooltip.hidden = true;
  }

  fetch(block.getAttribute("data-chart-url"), { credentials: "same-origin" })
    .then(function (response) { return response.json(); })
    .then(function (json) {
      if (json.error) {
        message(json.error, themeDanger);
        return;
      }

      from = new Date(json.from).getTime();
      to = new Date(json.to).getTime();
      points = (json.points || []).map(function (point) {
        return { t: new Date(point.at).getTime(), level: point.level, prestige: point.prestige, total: point.total };
      });
      render();
    })
    .catch(function () {
      message("не удалось загрузить график", themeDanger);
    });
})();

// Casino helpers shared by the games.
function casinoGroupThousands(n) {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, "\u00a0");
}

function casinoHex(buffer) {
  return Array.prototype.map.call(new Uint8Array(buffer), function (b) { return ("0" + b.toString(16)).slice(-2); }).join("");
}

function casinoRandomClientSeed() {
  var bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return casinoHex(bytes.buffer);
}

// casinoHmac resolves to HMAC-SHA256(key = serverSeed, message) as a
// DataView — both strings taken as UTF-8, exactly like the server.
function casinoHmac(serverSeed, message) {
  var encoder = new TextEncoder();
  return crypto.subtle.importKey("raw", encoder.encode(serverSeed), { name: "HMAC", hash: "SHA-256" }, false, ["sign"])
    .then(function (key) { return crypto.subtle.sign("HMAC", key, encoder.encode(message)); })
    .then(function (signature) { return new DataView(signature); });
}

// casinoShowBalance writes the balance into the page's balance field;
// with a flash ("win" or "loss") it briefly highlights the change.
function casinoShowBalance(root, raw, flash) {
  var balanceField = root.querySelector('[data-field="balance"]');
  balanceField.textContent = casinoGroupThousands(raw);
  balanceField.classList.remove("casino-balance-win", "casino-balance-loss");
  if (flash) {
    balanceField.offsetWidth; // restart the animation
    balanceField.classList.add("casino-balance-" + flash);
  }
}

// casinoTween animates over duration ms in script, frame by frame:
// render(position(t)) at every frame, then done().
function casinoTween(duration, position, render, done) {
  var start = null;
  function frame(now) {
    if (start === null) {
      start = now;
    }
    var t = Math.min(duration, now - start);
    render(position(t));
    if (t < duration) {
      requestAnimationFrame(frame);
      return;
    }
    done();
  }
  requestAnimationFrame(frame);
}

// casinoTeaseCurve is the distance covered t ms into a roll that eases
// out over fast ms to within crawl of total, then crawls the rest over
// slow ms — without stopping in between: the first part (a cubic Hermite
// curve) slows down to exactly the speed the crawl starts at.
function casinoTeaseCurve(total, crawl, fast, slow) {
  var main = total - crawl;
  var startSpeed = 2.5 * main / fast;
  var crawlSpeed = 2 * crawl / slow; // the crawl decelerates evenly to zero
  return function (t) {
    if (t <= fast) {
      var s = t / fast, s2 = s * s, s3 = s2 * s;
      return (s3 - 2 * s2 + s) * fast * startSpeed + (3 * s2 - 2 * s3) * main + (s3 - s2) * fast * crawlSpeed;
    }
    var u = Math.min(1, (t - fast) / slow);
    return main + crawl * (1 - (1 - u) * (1 - u));
  };
}

// casinoFillCode puts a game's verifier fields into its Python code's
// data-code-field spans — the game being checked, ready to copy and run.
function casinoFillCode(root) {
  root.querySelectorAll("[data-code-field]").forEach(function (span) {
    var input = root.querySelector('input[name="' + span.getAttribute("data-code-field") + '"]');
    if (!input || input.value === "") {
      return;
    }
    span.textContent = input.type === "number" ? String(parseInt(input.value, 10) || 0) : JSON.stringify(input.value);
  });
}

// Every verifier's Python code gets a "скопировать" button in its corner,
// and follows what's typed into the fields above it.
(function () {
  document.querySelectorAll("pre.roulette-code").forEach(function (pre) {
    var wrap = document.createElement("div");
    wrap.className = "casino-code";
    pre.parentNode.insertBefore(wrap, pre);
    wrap.appendChild(pre);
    var copy = document.createElement("button");
    copy.type = "button";
    copy.className = "btn casino-code-copy";
    copy.textContent = "скопировать";
    wrap.appendChild(copy);
    copy.addEventListener("click", function () {
      var done = function () {
        copy.textContent = "скопировано ✓";
        setTimeout(function () { copy.textContent = "скопировать"; }, 1500);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(pre.textContent).then(done, function () { selectCode(pre); });
      } else {
        selectCode(pre);
      }
    });
  });

  // Without the clipboard API (plain http), select the code for Ctrl+C.
  function selectCode(pre) {
    var range = document.createRange();
    range.selectNodeContents(pre);
    var selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
  }

  document.querySelectorAll(".roulette-fairness").forEach(function (details) {
    details.addEventListener("input", function (event) {
      if (event.target.name && event.target.name.indexOf("verify") === 0) {
        casinoFillCode(details);
      }
    });
  });
})();

function casinoSha256Hex(text) {
  return crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)).then(casinoHex);
}

// Roulette: betting board, wheel animation and the in-browser spin
// verifier. The server decides every spin; the wheel only shows it.
(function () {
  var root = document.querySelector("[data-roulette]");
  if (!root) {
    return;
  }

  var SVG_NS = "http://www.w3.org/2000/svg";
  var WHEEL_ORDER = [0, 32, 15, 19, 4, 21, 2, 25, 17, 34, 6, 27, 13, 36, 11, 30, 8, 23, 10, 5, 24, 16, 33, 1, 20, 14, 31, 9, 22, 18, 29, 7, 28, 12, 35, 3, 26];
  var RED = [1, 3, 5, 7, 9, 12, 14, 16, 18, 19, 21, 23, 25, 27, 30, 32, 34, 36];
  var POCKETS = 37;
  var ACCEPT_BELOW = 4294967289; // floor(2^32 / 37) * 37
  var STEP = 360 / POCKETS;
  var SPIN_MS = 4500;
  var TEASE_POCKETS = 2.5;
  var TEASE_MS = 2600;
  var COLOR_TEASE_SHARE = 1 / 3;

  var bets = {};
  var balance = parseInt(root.getAttribute("data-balance"), 10) || 0;
  var seedHash = root.getAttribute("data-seed-hash");
  var rotation = 0;
  var spinning = false;
  var customClientSeed = false;

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var chipInput = root.querySelector('input[name="chip"]');
  var clientSeedInput = root.querySelector('input[name="clientSeed"]');
  var spinButton = root.querySelector('[data-action="spin"]');
  var rotor = root.querySelector(".roulette-wheel-rotor");

  function colorOf(number) {
    if (number === 0) {
      return "green";
    }
    return RED.indexOf(number) >= 0 ? "red" : "black";
  }

  var groupThousands = casinoGroupThousands;
  var randomClientSeed = casinoRandomClientSeed;

  // --- wheel ---

  function polar(radius, degrees) {
    var radians = (degrees - 90) * Math.PI / 180;
    return [150 + radius * Math.cos(radians), 150 + radius * Math.sin(radians)];
  }

  function buildWheel() {
    WHEEL_ORDER.forEach(function (number, index) {
      var from = index * STEP - STEP / 2;
      var to = from + STEP;
      var outerFrom = polar(140, from), outerTo = polar(140, to);
      var innerFrom = polar(95, from), innerTo = polar(95, to);

      var pocket = document.createElementNS(SVG_NS, "path");
      pocket.setAttribute("d", "M" + outerFrom + " A140,140 0 0 1 " + outerTo + " L" + innerTo + " A95,95 0 0 0 " + innerFrom + " Z");
      pocket.setAttribute("class", "roulette-pocket roulette-" + colorOf(number));
      rotor.appendChild(pocket);

      var at = polar(120, index * STEP);
      var label = document.createElementNS(SVG_NS, "text");
      label.setAttribute("x", at[0]);
      label.setAttribute("y", at[1]);
      label.setAttribute("transform", "rotate(" + (index * STEP) + " " + at[0] + " " + at[1] + ")");
      label.setAttribute("class", "roulette-pocket-label");
      label.textContent = number;
      rotor.appendChild(label);
    });

    var hub = document.createElementNS(SVG_NS, "circle");
    hub.setAttribute("cx", 150);
    hub.setAttribute("cy", 150);
    hub.setAttribute("r", 95);
    hub.setAttribute("class", "roulette-hub");
    rotor.appendChild(hub);
  }

  // spinTo turns the wheel (always forward, several full turns) so that
  // number's pocket stops under the pointer at the top.
  // nearMiss decides whether the wheel should crawl over its last pockets.
  // Pockets pass the pointer in falling wheel index, so the ones passed
  // last are index + 1 and + 2, the ones never reached index − 1 and − 2.
  //
  //   - a number bet one or two pockets away: always;
  //   - a losing color bet next to a pocket of that color: on a share of
  //     such spins (COLOR_TEASE_SHARE) — colors alternate around the wheel,
  //     so nearly every lost color bet qualifies, and crawling on each
  //     would only drag. Zero next to both colors always teases.
  //
  // It only changes the animation's pace: the number is the server's.
  function nearMiss(number, betNumbers, betColors) {
    var index = WHEEL_ORDER.indexOf(number);
    var near = function (offset) { return WHEEL_ORDER[(index + offset + POCKETS) % POCKETS]; };

    var numberMiss = betNumbers.some(function (bet) {
      var distance = (WHEEL_ORDER.indexOf(bet) - index + POCKETS) % POCKETS;
      return bet !== number && (distance === 1 || distance === 2 || distance === POCKETS - 1 || distance === POCKETS - 2);
    });
    if (numberMiss) {
      return true;
    }

    var colorMiss = betColors.some(function (color) {
      return colorOf(number) !== color && (colorOf(near(1)) === color || colorOf(near(-1)) === color);
    });
    return colorMiss && (number === 0 || Math.random() < COLOR_TEASE_SHARE);
  }

  // spinTo turns the wheel (always forward, several full turns) so that
  // number's pocket stops under the pointer at the top. The number is the
  // server's; on a near miss the wheel only takes its time over the last
  // pockets — it still stops exactly there.
  function spinTo(number, betNumbers, betColors, done) {
    var index = WHEEL_ORDER.indexOf(number);
    var target = ((-index * STEP) % 360 + 360) % 360;
    var current = ((rotation % 360) + 360) % 360;
    var jitter = (Math.random() - 0.5) * STEP * 0.6;
    var from = rotation;
    rotation += 360 * 5 + ((target - current + 360) % 360) + jitter;

    var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    var wheelBlock = root.querySelector(".roulette-wheel-block");

    if (reduceMotion || !nearMiss(number, betNumbers, betColors)) {
      var duration = reduceMotion ? 300 : SPIN_MS;
      rotor.style.transitionDuration = duration + "ms";
      rotor.style.transform = "rotate(" + rotation + "deg)";
      setTimeout(done, duration + 50);
      return;
    }

    // Near miss: one continuous roll that crawls over the last two and a
    // half pockets, driven frame by frame (a CSS transition can't slow
    // into a crawl without stopping first).
    rotor.style.transitionDuration = "0ms";
    var curve = casinoTeaseCurve(rotation - from, TEASE_POCKETS * STEP, SPIN_MS, TEASE_MS);
    setTimeout(function () { wheelBlock.classList.add("roulette-tease"); }, SPIN_MS);
    casinoTween(SPIN_MS + TEASE_MS, curve, function (distance) {
      rotor.style.transform = "rotate(" + (from + distance) + "deg)";
    }, function () {
      wheelBlock.classList.remove("roulette-tease");
      done();
    });
  }

  // --- bets ---

  // betKey: "n17" for a number, "dozen2" / "column3" for those, the kind
  // itself for the even-money bets.
  function betKey(cell) {
    var kind = cell.getAttribute("data-bet-kind");
    if (kind === "number") {
      return "n" + cell.getAttribute("data-bet-number");
    }
    if (kind === "dozen" || kind === "column") {
      return kind + cell.getAttribute("data-bet-number");
    }
    return kind;
  }

  function totalStake() {
    return Object.keys(bets).reduce(function (sum, key) { return sum + bets[key]; }, 0);
  }

  function renderBets() {
    root.querySelectorAll(".roulette-cell").forEach(function (cell) {
      var amount = bets[betKey(cell)];
      cell.querySelector(".roulette-chip").textContent = amount ? groupThousands(amount) : "";
      cell.classList.toggle("has-bet", !!amount);
    });
    field("stake").textContent = groupThousands(totalStake());
    spinButton.disabled = spinning || totalStake() === 0;
  }

  root.querySelectorAll(".roulette-cell").forEach(function (cell) {
    cell.addEventListener("click", function () {
      if (spinning) {
        return;
      }
      var chip = parseInt(chipInput.value, 10);
      if (!(chip >= 1)) {
        showErrorPopup("Фишка — целое число от 1");
        return;
      }
      var key = betKey(cell);
      bets[key] = (bets[key] || 0) + chip;
      renderBets();
    });
  });

  root.querySelector('[data-action="clear"]').addEventListener("click", function () {
    if (!spinning) {
      bets = {};
      renderBets();
    }
  });

  function requestBets() {
    return Object.keys(bets).map(function (key) {
      if (/^n\d+$/.test(key)) {
        return { kind: "number", number: parseInt(key.slice(1), 10), amount: bets[key] };
      }
      var split = /^(dozen|column)(\d)$/.exec(key);
      if (split) {
        return { kind: split[1], number: parseInt(split[2], 10), amount: bets[key] };
      }
      return { kind: key, number: 0, amount: bets[key] };
    });
  }

  // --- spin ---

  function setSeedHash(hash) {
    seedHash = hash;
    field("seedHash").textContent = hash;
  }

  function showResult(spin) {
    var result = field("result");
    result.textContent = "";
    var badge = document.createElement("span");
    badge.className = "roulette-number roulette-" + spin.color;
    badge.textContent = spin.number;
    result.appendChild(badge);
    result.appendChild(document.createTextNode(" " + spin.net + "💵"));
    result.className = "roulette-result " + (spin.isWin ? "casino-credit" : "casino-debit");
  }

  function spinRow(spin) {
    var row = document.createElement("tr");
    row.setAttribute("data-spin-id", spin.id);
    row.setAttribute("data-server-seed", spin.serverSeed);
    row.setAttribute("data-server-seed-hash", spin.serverSeedHash);
    row.setAttribute("data-client-seed", spin.clientSeed);
    row.setAttribute("data-number", spin.number);

    var cell = function (text, className) {
      var td = document.createElement("td");
      if (className) {
        td.className = className;
      }
      if (text !== null) {
        td.textContent = text;
      }
      row.appendChild(td);
      return td;
    };

    cell(spin.date);
    cell(spin.bets);
    var numberCell = cell(null);
    var badge = document.createElement("span");
    badge.className = "roulette-number roulette-" + spin.color;
    badge.textContent = spin.number;
    numberCell.appendChild(badge);
    cell(spin.stake);
    cell(spin.payout);
    cell(spin.net, spin.isWin ? "casino-credit" : "casino-debit");
    var verifyCell = cell(null);
    var verify = document.createElement("button");
    verify.type = "button";
    verify.className = "link roulette-verify-spin";
    verify.textContent = "проверить";
    verifyCell.appendChild(verify);

    return row;
  }

  spinButton.addEventListener("click", function () {
    var stake = totalStake();
    if (spinning || stake === 0) {
      return;
    }
    if (stake > balance) {
      showErrorPopup("Не хватает денег на балансе");
      return;
    }

    var clientSeed = clientSeedInput.value;
    spinning = true;
    renderBets();
    casinoShowBalance(root, balance - stake);

    fetch(root.getAttribute("data-spin-url"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ seedHash: seedHash, clientSeed: clientSeed, bets: requestBets() })
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.nextSeedHash) {
          setSeedHash(json.nextSeedHash);
        }
        if (json.error) {
          throw new Error(json.error);
        }

        var betNumbers = Object.keys(bets).filter(function (key) { return /^n\d+$/.test(key); }).map(function (key) { return parseInt(key.slice(1), 10); });
        var betColors = Object.keys(bets).filter(function (key) { return key === "red" || key === "black"; });
        spinTo(json.spin.number, betNumbers, betColors, function () {
          showResult(json.spin);
          balance = json.balanceRaw;
          casinoShowBalance(root, balance, json.spin.isWin ? "win" : "loss");
          field("history").insertBefore(spinRow(json.spin), field("history").firstChild);
          root.querySelector(".roulette-history-empty").hidden = true;
          if (!customClientSeed) {
            clientSeedInput.value = randomClientSeed();
          }
          spinning = false;
          renderBets();
        });
      })
      .catch(function (error) {
        spinning = false;
        renderBets();
        casinoShowBalance(root, balance);
        showErrorPopup(error && error.message ? error.message : "Не удалось сыграть спин");
      });
  });

  // --- fairness ---

  clientSeedInput.value = randomClientSeed();
  clientSeedInput.addEventListener("input", function () {
    customClientSeed = true;
  });
  root.querySelector('[data-action="new-client-seed"]').addEventListener("click", function () {
    clientSeedInput.value = randomClientSeed();
    customClientSeed = false;
  });

  function computeSpin(serverSeed, clientSeed) {
    function round(r) {
      return casinoHmac(serverSeed, r === 0 ? clientSeed : clientSeed + ":" + r).then(function (view) {
        for (var offset = 0; offset + 4 <= view.byteLength; offset += 4) {
          var value = view.getUint32(offset);
          if (value < ACCEPT_BELOW) {
            return value % POCKETS;
          }
        }
        return round(r + 1);
      });
    }
    return round(0);
  }

  var verifyInputs = {
    serverSeed: root.querySelector('input[name="verifyServerSeed"]'),
    serverSeedHash: root.querySelector('input[name="verifyServerSeedHash"]'),
    clientSeed: root.querySelector('input[name="verifyClientSeed"]'),
    number: root.querySelector('input[name="verifyNumber"]')
  };

  function verify() {
    casinoFillCode(root);
    var out = field("verifyResult");
    if (!window.crypto || !crypto.subtle) {
      out.textContent = "Проверка в браузере работает только по https";
      return;
    }

    var serverSeed = verifyInputs.serverSeed.value;
    var expectedHash = verifyInputs.serverSeedHash.value.trim().toLowerCase();
    var clientSeed = verifyInputs.clientSeed.value;
    var expectedNumber = verifyInputs.number.value === "" ? null : parseInt(verifyInputs.number.value, 10);

    Promise.all([
      casinoSha256Hex(serverSeed),
      computeSpin(serverSeed, clientSeed)
    ]).then(function (results) {
      var hashOk = results[0] === expectedHash;
      var numberOk = expectedNumber === null || results[1] === expectedNumber;
      out.textContent =
        (hashOk ? "✅ хеш совпал" : "❌ хеш не совпал: " + results[0]) +
        " · число " + results[1] +
        (expectedNumber === null ? "" : (numberOk ? " ✅" : " ❌ записано " + expectedNumber));
      out.className = "roulette-verify-result " + (hashOk && numberOk ? "casino-credit" : "casino-debit");
    });
  }

  root.querySelector('[data-action="verify"]').addEventListener("click", verify);

  // "проверить" in a history row: unfold the fairness block, fill it in
  // with that spin and check it right away.
  field("history").addEventListener("click", function (event) {
    var button = event.target.closest(".roulette-verify-spin");
    if (!button) {
      return;
    }
    var row = button.closest("tr");
    verifyInputs.serverSeed.value = row.getAttribute("data-server-seed");
    verifyInputs.serverSeedHash.value = row.getAttribute("data-server-seed-hash");
    verifyInputs.clientSeed.value = row.getAttribute("data-client-seed");
    verifyInputs.number.value = row.getAttribute("data-number");
    var details = root.querySelector(".roulette-fairness");
    details.open = true;
    details.scrollIntoView({ behavior: "smooth", block: "start" });
    verify();
  });

  buildWheel();
  renderBets();
})();

// Slots: three reels through a 3×3 window. The server decides the stops;
// the reels only roll to them.
(function () {
  var root = document.querySelector("[data-slots]");
  if (!root) {
    return;
  }

  var STRIPS = JSON.parse(root.getAttribute("data-strips"));
  var LINES = JSON.parse(root.getAttribute("data-lines"));
  var JACKPOT = root.getAttribute("data-jackpot");
  var REEL = 32;
  var COPIES = 8;
  var DURATIONS = [1600, 2100, 2600];
  // Starts on the player's last choice (their latest spin's lines), or 1.
  var lines = parseInt(root.getAttribute("data-lines-picked"), 10) || 1;
  var linesSvg = root.querySelector(".slots-lines");
  var TEASE_CELLS = 4;
  var TEASE_MS = 2400;
  var BED = "🛌";

  var balance = parseInt(root.getAttribute("data-balance"), 10) || 0;
  var seedHash = root.getAttribute("data-seed-hash");
  var positions = [REEL, REEL, REEL]; // top-row index into each repeated strip
  var spinning = false;
  var customClientSeed = false;

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var lineBetInput = root.querySelector('input[name="lineBet"]');
  var clientSeedInput = root.querySelector('input[name="clientSeed"]');
  var spinButton = root.querySelector('[data-action="spin"]');
  var strips = root.querySelectorAll(".slots-strip");

  // Each reel is its strip repeated COPIES times, so it can roll several
  // turns forward and then quietly jump back to the same symbol in the
  // second copy.
  strips.forEach(function (strip, reel) {
    for (var copy = 0; copy < COPIES; copy++) {
      STRIPS[reel].forEach(function (emoji) {
        var cell = document.createElement("div");
        cell.className = "slots-cell";
        cell.textContent = emoji;
        strip.appendChild(cell);
      });
    }
  });

  function cellHeight() {
    return strips[0].firstChild.offsetHeight;
  }

  function place(reel, index, duration) {
    positions[reel] = index;
    strips[reel].style.transitionDuration = duration + "ms";
    strips[reel].style.transform = "translateY(" + (-index * cellHeight()) + "px)";
  }

  function lineBet() {
    var value = parseInt(lineBetInput.value, 10);
    return value >= 1 ? value : 0;
  }

  function linesWord(count) {
    return count === 1 ? "линия" : (count < 5 ? "линии" : "линий");
  }

  function renderStake() {
    field("stake").textContent = casinoGroupThousands(lineBet()) + " × " + lines + " = " + casinoGroupThousands(lineBet() * lines);
    field("linesLabel").textContent = lines + " " + linesWord(lines);
    spinButton.disabled = spinning || lineBet() === 0;
    root.querySelectorAll("[data-lines]").forEach(function (button) {
      button.classList.toggle("selected", parseInt(button.getAttribute("data-lines"), 10) === lines);
      button.disabled = spinning;
    });
  }

  // drawLines traces the played lines through the middle of their cells,
  // numbered at the window's edge.
  function drawLines() {
    var windowBox = root.querySelector(".slots-window").getBoundingClientRect();
    var reelBoxes = Array.prototype.map.call(root.querySelectorAll(".slots-reel"), function (reel) { return reel.getBoundingClientRect(); });
    var cell = cellHeight();
    linesSvg.setAttribute("viewBox", "0 0 " + windowBox.width + " " + windowBox.height);
    var parts = [];
    LINES.slice(0, lines).forEach(function (rows, line) {
      var points = rows.map(function (row, reel) {
        var box = reelBoxes[reel];
        return [box.left - windowBox.left + box.width / 2, box.top - windowBox.top + (row + 0.5) * cell];
      });
      parts.push('<polyline points="' + points.map(function (point) { return point.join(","); }).join(" ") + '" />');
      // Rows are numbered on the left; the diagonals, which start where
      // rows do, on the right where they end.
      var left = (reelBoxes[0].left - windowBox.left) / 2;
      var right = windowBox.width - (windowBox.right - reelBoxes[2].right) / 2;
      var diagonal = rows[0] !== rows[2];
      var anchor = diagonal ? points[2] : points[0];
      parts.push('<text x="' + (diagonal ? right : left) + '" y="' + anchor[1] + '">' + (line + 1) + "</text>");
    });
    linesSvg.innerHTML = parts.join("");
  }

  function clearHits() {
    root.querySelectorAll(".slots-hit").forEach(function (cell) { cell.classList.remove("slots-hit"); });
  }

  // showHits lights up what won on each winning line: all three cells of
  // a triple, but only the jackpot symbols when the line pays for those
  // alone — the other symbols on it didn't win anything.
  function showHits(wins) {
    wins.forEach(function (win) {
      var cells = LINES[win.line].map(function (row, reel) {
        return strips[reel].children[positions[reel] + row];
      });
      var triple = cells[0].textContent === cells[1].textContent && cells[1].textContent === cells[2].textContent;
      cells.forEach(function (cell) {
        if (triple || cell.textContent === JACKPOT) {
          cell.classList.add("slots-hit");
        }
      });
    });
  }

  // teases: the first two reels already line up two of the same paying
  // symbol on some line, so the last reel decides a win. That's true of
  // winning and losing spins alike — the reels don't hint at the outcome.
  function teases(stops) {
    return LINES.slice(0, lines).some(function (rows) {
      var first = STRIPS[0][(stops[0] + rows[0]) % REEL];
      var second = STRIPS[1][(stops[1] + rows[1]) % REEL];
      return first === second && first !== BED;
    });
  }

  // rollTo rolls every reel to the server's stops. When the last reel
  // decides a win, it rolls longer and crawls over its last cells — it
  // still lands on exactly the same stop.
  function rollTo(stops, done) {
    var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    var tease = !reduceMotion && teases(stops);
    var reels = root.querySelectorAll(".slots-reel");
    var longest = 0;
    var settled = false; // a late animation frame must not move a settled reel
    stops.forEach(function (stop, reel) {
      // Start from the second copy, roll 3 + reel full turns, land on stop.
      place(reel, positions[reel] % REEL + REEL, 0);
      strips[reel].getBoundingClientRect(); // apply the jump before the roll starts
      var target = REEL + REEL * (3 + reel) + stop;
      var duration = reduceMotion ? 200 : DURATIONS[reel];

      if (tease && reel === stops.length - 1) {
        // One continuous roll that crawls over the last cells, frame by frame.
        var from = positions[reel];
        var curve = casinoTeaseCurve(target - from, TEASE_CELLS, duration, TEASE_MS);
        setTimeout(function () { reels[reel].classList.add("slots-reel-tease"); }, duration);
        casinoTween(duration + TEASE_MS, curve, function (distance) {
          if (!settled) {
            place(reel, from + distance, 0);
          }
        }, function () {});
        duration += TEASE_MS;
      } else {
        place(reel, target, duration);
      }
      longest = Math.max(longest, duration);
    });

    setTimeout(function () {
      settled = true;
      reels.forEach(function (reel) { reel.classList.remove("slots-reel-tease"); });
      stops.forEach(function (stop, reel) { place(reel, REEL + stop, 0); });
      done();
    }, longest + 50);
  }

  function spinRow(spin) {
    var row = document.createElement("tr");
    row.setAttribute("data-spin-id", spin.id);
    row.setAttribute("data-server-seed", spin.serverSeed);
    row.setAttribute("data-server-seed-hash", spin.serverSeedHash);
    row.setAttribute("data-client-seed", spin.clientSeed);
    row.setAttribute("data-stops", spin.stops.join(","));

    var cell = function (className) {
      var td = document.createElement("td");
      if (className) {
        td.className = className;
      }
      row.appendChild(td);
      return td;
    };

    cell().textContent = spin.date;
    var mini = cell("slots-mini");
    spin.window.forEach(function (line, i) {
      if (i > 0) {
        mini.appendChild(document.createElement("br"));
      }
      mini.appendChild(document.createTextNode(line));
    });
    cell().textContent = spin.stake;
    cell().textContent = spin.payout;
    cell(spin.isWin ? "casino-credit" : "casino-debit").textContent = spin.net;
    var verify = document.createElement("button");
    verify.type = "button";
    verify.className = "link slots-verify-spin";
    verify.textContent = "проверить";
    cell().appendChild(verify);

    return row;
  }

  lineBetInput.addEventListener("input", renderStake);
  root.querySelectorAll("[data-lines]").forEach(function (button) {
    button.addEventListener("click", function () {
      if (!spinning) {
        lines = parseInt(button.getAttribute("data-lines"), 10);
        renderStake();
        drawLines();
      }
    });
  });
  window.addEventListener("resize", drawLines);

  spinButton.addEventListener("click", function () {
    var bet = lineBet();
    if (spinning || bet === 0) {
      return;
    }
    if (bet * lines > balance) {
      showErrorPopup("Не хватает денег на балансе");
      return;
    }

    spinning = true;
    renderStake();
    clearHits();
    casinoShowBalance(root, balance - bet * lines);
    field("result").textContent = "";

    fetch(root.getAttribute("data-spin-url"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ seedHash: seedHash, clientSeed: clientSeedInput.value, lineBet: bet, lines: lines })
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.nextSeedHash) {
          seedHash = json.nextSeedHash;
          field("seedHash").textContent = seedHash;
        }
        if (json.error) {
          throw new Error(json.error);
        }

        rollTo(json.spin.stops, function () {
          showHits(json.spin.wins);
          var result = field("result");
          result.textContent = json.spin.wins.length ? json.spin.net + "💵" : "мимо";
          result.className = "slots-result " + (json.spin.isWin ? "casino-credit" : "casino-debit");
          balance = json.balanceRaw;
          casinoShowBalance(root, balance, json.spin.isWin ? "win" : "loss");
          field("history").insertBefore(spinRow(json.spin), field("history").firstChild);
          root.querySelector(".roulette-history-empty").hidden = true;
          if (!customClientSeed) {
            clientSeedInput.value = casinoRandomClientSeed();
          }
          spinning = false;
          renderStake();
        });
      })
      .catch(function (error) {
        spinning = false;
        renderStake();
        casinoShowBalance(root, balance);
        showErrorPopup(error && error.message ? error.message : "Не удалось сыграть спин");
      });
  });

  clientSeedInput.value = casinoRandomClientSeed();
  clientSeedInput.addEventListener("input", function () {
    customClientSeed = true;
  });
  root.querySelector('[data-action="new-client-seed"]').addEventListener("click", function () {
    clientSeedInput.value = casinoRandomClientSeed();
    customClientSeed = false;
  });

  function computeStops(serverSeed, clientSeed) {
    return casinoHmac(serverSeed, clientSeed).then(function (view) {
      return [0, 1, 2].map(function (reel) { return view.getUint32(reel * 4) % REEL; });
    });
  }

  var verifyInputs = {
    serverSeed: root.querySelector('input[name="verifyServerSeed"]'),
    serverSeedHash: root.querySelector('input[name="verifyServerSeedHash"]'),
    clientSeed: root.querySelector('input[name="verifyClientSeed"]'),
    stops: root.querySelector('input[name="verifyStops"]')
  };

  function verify() {
    casinoFillCode(root);
    var out = field("verifyResult");
    if (!window.crypto || !crypto.subtle) {
      out.textContent = "Проверка в браузере работает только по https";
      return;
    }

    var expectedHash = verifyInputs.serverSeedHash.value.trim().toLowerCase();
    var expectedStops = verifyInputs.stops.value.replace(/\s/g, "");

    Promise.all([
      casinoSha256Hex(verifyInputs.serverSeed.value),
      computeStops(verifyInputs.serverSeed.value, verifyInputs.clientSeed.value)
    ]).then(function (results) {
      var hashOk = results[0] === expectedHash;
      var stops = results[1].join(",");
      var stopsOk = expectedStops === "" || stops === expectedStops;
      out.textContent =
        (hashOk ? "✅ хеш совпал" : "❌ хеш не совпал: " + results[0]) +
        " · барабаны " + stops +
        (expectedStops === "" ? "" : (stopsOk ? " ✅" : " ❌ записано " + expectedStops));
      out.className = "roulette-verify-result " + (hashOk && stopsOk ? "casino-credit" : "casino-debit");
    });
  }

  root.querySelector('[data-action="verify"]').addEventListener("click", verify);

  field("history").addEventListener("click", function (event) {
    var button = event.target.closest(".slots-verify-spin");
    if (!button) {
      return;
    }
    var row = button.closest("tr");
    verifyInputs.serverSeed.value = row.getAttribute("data-server-seed");
    verifyInputs.serverSeedHash.value = row.getAttribute("data-server-seed-hash");
    verifyInputs.clientSeed.value = row.getAttribute("data-client-seed");
    verifyInputs.stops.value = row.getAttribute("data-stops");
    var details = root.querySelector(".roulette-fairness");
    details.open = true;
    details.scrollIntoView({ behavior: "smooth", block: "start" });
    verify();
  });

  // Start on the latest spin's stops, so the window matches the history.
  var latest = field("history").querySelector("tr");
  var initialStops = latest ? latest.getAttribute("data-stops").split(",").map(Number) : [0, 0, 0];
  initialStops.forEach(function (stop, reel) { place(reel, REEL + stop, 0); });
  renderStake();
  drawLines();
})();

// Instant lottery: up to six tickets are bought (and settled) at once;
// the page covers each with a foil the player scratches off.
(function () {
  var root = document.querySelector("[data-lottery]");
  if (!root) {
    return;
  }

  var SYMBOLS = JSON.parse(root.getAttribute("data-symbols"));
  var PRIZES = [["J", 1000, 1], ["D", 200, 5], ["L", 50, 20], ["C", 10, 100], ["B", 3, 600], ["X", 2, 1000], ["Z", 1, 1600]];
  var REVEAL_AT = 0.5; // a cell opens by itself once half of it is scratched
  // "открыть всё": tickets are scratched all at once (each starting a bit
  // after the previous one), so it takes about two seconds however many.
  var AUTO_CELL_MS = 150; // one cell's coin stroke
  var AUTO_PAUSE_MS = 30;
  var AUTO_LAST_MS = 600; // …and the last one, when it may complete a pair
  var AUTO_STAGGER_MS = 80;

  var balance = parseInt(root.getAttribute("data-balance"), 10) || 0;
  var seedHash = root.getAttribute("data-seed-hash");
  var count = 1;
  var busy = false; // buying, or tickets still under foil
  var purchase = null; // the bought purchase still being scratched
  var tickets = []; // the tickets on screen
  var customClientSeed = false;

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var priceInput = root.querySelector('input[name="price"]');
  var clientSeedInput = root.querySelector('input[name="clientSeed"]');
  var buyButton = root.querySelector('[data-action="buy"]');
  var revealButton = root.querySelector('[data-action="reveal"]');
  var container = field("tickets");

  function price() {
    var value = parseInt(priceInput.value, 10);
    return value >= 1 ? value : 0;
  }

  function renderControls() {
    field("total").textContent = casinoGroupThousands(price() * count);
    buyButton.disabled = busy || price() === 0;
    revealButton.hidden = !purchase;
    root.querySelectorAll(".lottery-count").forEach(function (button) {
      button.classList.toggle("selected", parseInt(button.getAttribute("data-count"), 10) === count);
      button.disabled = busy;
    });
  }

  function winLetter(number) {
    var upTo = 0;
    for (var i = 0; i < PRIZES.length; i++) {
      upTo += PRIZES[i][2];
      if (number < upTo) {
        return PRIZES[i][0];
      }
    }
    return "";
  }

  // --- one ticket: nine cells under its own foil ---

  function Ticket() {
    var ticket = this;
    this.el = document.createElement("div");
    this.el.className = "lottery-ticket";
    var grid = document.createElement("div");
    grid.className = "lottery-grid";
    this.cells = [];
    for (var i = 0; i < 9; i++) {
      var cell = document.createElement("div");
      cell.className = "lottery-cell";
      grid.appendChild(cell);
      this.cells.push(cell);
    }
    this.canvas = document.createElement("canvas");
    this.canvas.className = "lottery-foil";
    this.canvas.setAttribute("aria-label", "защитный слой билета");
    this.el.appendChild(grid);
    this.el.appendChild(this.canvas);
    this.context = this.canvas.getContext("2d");
    this.revealed = [];
    this.view = null; // the bought ticket, once known
    this.open = true;
    this.last = null;
    this.strokes = 0;

    this.canvas.addEventListener("pointerdown", function (event) {
      if (!ticket.manual()) {
        return;
      }
      try {
        ticket.canvas.setPointerCapture(event.pointerId);
      } catch (error) {
        // Scratching works without capture, just stops at the ticket's edge.
      }
      ticket.last = null;
      ticket.scratch(event);
    });
    this.canvas.addEventListener("pointermove", function (event) {
      if (event.buttons) {
        ticket.scratch(event);
      }
    });
    ["pointerup", "pointercancel"].forEach(function (type) {
      ticket.canvas.addEventListener(type, function () {
        ticket.last = null;
        ticket.check();
      });
    });
  }

  Ticket.prototype.scratchable = function () {
    return !this.open && this.view !== null;
  };

  // manual: scratchable by hand — not while the coin is wiping it.
  Ticket.prototype.manual = function () {
    return this.scratchable() && !this.auto;
  };

  Ticket.prototype.cellRect = function (index) {
    var cell = this.cells[index];
    var scale = this.canvas.width / this.canvas.getBoundingClientRect().width;
    // Cells and the canvas share the ticket as offset parent; the canvas
    // starts inside the ticket's padding, so measure from the canvas.
    return {
      x: (cell.offsetLeft - this.canvas.offsetLeft) * scale,
      y: (cell.offsetTop - this.canvas.offsetTop) * scale,
      w: cell.offsetWidth * scale,
      h: cell.offsetHeight * scale
    };
  };

  Ticket.prototype.cover = function () {
    var box = this.canvas.getBoundingClientRect();
    var ratio = window.devicePixelRatio || 1;
    this.canvas.width = Math.round(box.width * ratio);
    this.canvas.height = Math.round(box.height * ratio);

    var context = this.context;
    context.globalCompositeOperation = "source-over";
    var foil = context.createLinearGradient(0, 0, this.canvas.width, this.canvas.height);
    foil.addColorStop(0, "#8f969c");
    foil.addColorStop(0.5, "#d9dee2");
    foil.addColorStop(1, "#8f969c");
    for (var i = 0; i < 9; i++) {
      var rect = this.cellRect(i);
      context.fillStyle = foil;
      context.fillRect(rect.x, rect.y, rect.w, rect.h);
      context.fillStyle = "rgba(0, 0, 0, 0.35)";
      context.font = Math.round(rect.h * 0.4) + "px sans-serif";
      context.textAlign = "center";
      context.textBaseline = "middle";
      context.fillText("?", rect.x + rect.w / 2, rect.y + rect.h / 2);
    }
    this.revealed = [false, false, false, false, false, false, false, false, false];
    this.open = false;
  };

  Ticket.prototype.show = function (view) {
    this.view = view;
    for (var i = 0; i < 9; i++) {
      this.cells[i].textContent = view.cells[i];
    }
  };

  Ticket.prototype.clearCell = function (index) {
    var rect = this.cellRect(index);
    this.context.clearRect(rect.x - 1, rect.y - 1, rect.w + 2, rect.h + 2);
    this.revealed[index] = true;
    this.updatePairs();
  };

  // updatePairs makes two open cells of the same symbol pulse while the
  // ticket is still being scratched — one more and it's a triple.
  Ticket.prototype.updatePairs = function () {
    var counts = {};
    var ticket = this;
    this.cells.forEach(function (cell, i) {
      if (ticket.revealed[i]) {
        counts[cell.textContent] = (counts[cell.textContent] || 0) + 1;
      }
    });
    this.cells.forEach(function (cell, i) {
      cell.classList.toggle("lottery-pair", !ticket.open && ticket.revealed[i] && counts[cell.textContent] === 2);
    });
  };

  // revealOrder: cells to scratch automatically, for suspense — singles
  // first, then symbols that come twice or more, so a possible triple is
  // left for last. The ticket is already settled; this is only the order
  // the foil comes off in.
  Ticket.prototype.revealOrder = function () {
    var counts = {};
    var letters = this.view.letters;
    for (var i = 0; i < 9; i++) {
      counts[letters.charAt(i)] = (counts[letters.charAt(i)] || 0) + 1;
    }
    var order = [];
    for (var j = 0; j < 9; j++) {
      if (!this.revealed[j]) {
        order.push(j);
      }
    }
    order.sort(function (a, b) {
      return (counts[letters.charAt(a)] - counts[letters.charAt(b)]) || (a - b);
    });
    return order;
  };

  // scratchCell wipes one cell with a zigzag coin stroke over duration ms.
  Ticket.prototype.scratchCell = function (index, duration, done) {
    var ticket = this, rect = this.cellRect(index), context = this.context;
    var passes = 4, start = null, last = null;
    function pointAt(t) {
      var pass = Math.min(passes - 1, Math.floor(t * passes));
      var along = t * passes - pass;
      var x = pass % 2 ? 1 - along : along;
      return { x: rect.x + rect.w * (0.1 + 0.8 * x), y: rect.y + rect.h * (0.15 + 0.7 * (pass + along * 0.5) / passes) };
    }
    function frame(now) {
      if (start === null) {
        start = now;
      }
      var t = Math.min(1, (now - start) / duration);
      var point = pointAt(t);
      context.globalCompositeOperation = "destination-out";
      context.lineWidth = rect.h * 0.38;
      context.lineCap = "round";
      context.beginPath();
      context.moveTo((last || point).x, (last || point).y);
      context.lineTo(point.x, point.y);
      context.stroke();
      last = point;
      if (t < 1) {
        requestAnimationFrame(frame);
        return;
      }
      ticket.clearCell(index);
      done();
    }
    requestAnimationFrame(frame);
  };

  // autoReveal scratches the whole ticket cell by cell; the last cell,
  // when it can still complete a pair, comes off slowly.
  Ticket.prototype.autoReveal = function (done) {
    if (!this.scratchable()) {
      done();
      return;
    }
    var ticket = this, order = this.revealOrder(), step = 0;
    this.auto = true;
    function next() {
      if (step >= order.length) {
        ticket.auto = false;
        ticket.finish();
        done();
        return;
      }
      var index = order[step++];
      var tense = step === order.length && ticket.el.querySelector(".lottery-pair");
      ticket.scratchCell(index, tense ? AUTO_LAST_MS : AUTO_CELL_MS, function () {
        setTimeout(next, tense ? 0 : AUTO_PAUSE_MS);
      });
    }
    next();
  };

  Ticket.prototype.scratchedShare = function (index) {
    var rect = this.cellRect(index);
    var pixels = this.context.getImageData(Math.round(rect.x), Math.round(rect.y), Math.max(1, Math.round(rect.w)), Math.max(1, Math.round(rect.h))).data;
    var clear = 0, total = 0;
    for (var p = 3; p < pixels.length; p += 4 * 16) {
      total++;
      if (pixels[p] === 0) {
        clear++;
      }
    }
    return total ? clear / total : 0;
  };

  Ticket.prototype.check = function () {
    if (!this.manual()) {
      return;
    }
    for (var i = 0; i < 9; i++) {
      if (!this.revealed[i] && this.scratchedShare(i) >= REVEAL_AT) {
        this.clearCell(i);
      }
    }
    if (this.revealed.every(Boolean)) {
      this.finish();
    }
  };

  Ticket.prototype.scratch = function (event) {
    if (!this.manual()) {
      return;
    }
    var box = this.canvas.getBoundingClientRect();
    var scale = this.canvas.width / box.width;
    var point = { x: (event.clientX - box.left) * scale, y: (event.clientY - box.top) * scale };
    var context = this.context;
    context.globalCompositeOperation = "destination-out";
    context.lineWidth = this.cellRect(0).h * 0.38;
    context.lineCap = "round";
    context.lineJoin = "round";
    context.beginPath();
    context.moveTo((this.last || point).x, (this.last || point).y);
    context.lineTo(point.x, point.y);
    context.stroke();
    this.last = point;
    if (++this.strokes % 12 === 0) {
      this.check();
    }
  };

  Ticket.prototype.revealAll = function () {
    if (!this.scratchable()) {
      return;
    }
    for (var i = 0; i < 9; i++) {
      this.clearCell(i);
    }
    this.finish();
  };

  // finish: the whole ticket is open — show its win, and settle the
  // purchase once it was the last one.
  Ticket.prototype.finish = function () {
    this.open = true;
    this.updatePairs();
    var letter = this.view.win ? winLetter(this.view.number) : "";
    var ticket = this;
    if (letter) {
      this.cells.forEach(function (cell, i) {
        if (ticket.view.letters.charAt(i) === letter) {
          cell.classList.add("lottery-hit");
        }
      });
    }
    this.el.classList.add(this.view.isWin ? "lottery-ticket-win" : "lottery-ticket-done");
    if (tickets.every(function (t) { return t.open; })) {
      finishPurchase();
    }
  };

  // --- buying ---

  function layout(views, opened) {
    container.textContent = "";
    container.classList.toggle("lottery-many", views.length > 1);
    tickets = views.map(function (view) {
      var ticket = new Ticket();
      container.appendChild(ticket.el);
      if (view) {
        ticket.show(view);
      }
      if (!opened) {
        ticket.cover();
      }
      return ticket;
    });
  }

  function finishPurchase() {
    if (!purchase) {
      return;
    }
    var json = purchase;
    purchase = null;

    // balance still holds what it was before the purchase.
    var net = json.balanceRaw - balance, wins = [];
    json.tickets.forEach(function (view) {
      if (view.win) {
        wins.push(view.win + view.win + view.win);
      }
    });
    var result = field("result");
    var netLabel = (net < 0 ? "−" : "+") + casinoGroupThousands(Math.abs(net)) + "💵";
    result.textContent = (wins.length ? wins.join(" ") + " " : "без выигрыша ") + netLabel;
    result.className = "slots-result " + (net > 0 ? "casino-credit" : "casino-debit");

    balance = json.balanceRaw;
    casinoShowBalance(root, balance, net > 0 ? "win" : "loss");
    json.tickets.forEach(function (view) {
      field("history").insertBefore(ticketRow(view), field("history").firstChild);
    });
    root.querySelector(".roulette-history-empty").hidden = true;
    busy = false;
    renderControls();
  }

  function ticketRow(ticket) {
    var row = document.createElement("tr");
    row.setAttribute("data-ticket-id", ticket.id);
    row.setAttribute("data-server-seed", ticket.serverSeed);
    row.setAttribute("data-server-seed-hash", ticket.serverSeedHash);
    row.setAttribute("data-client-seed", ticket.clientSeed);
    row.setAttribute("data-index", ticket.index);
    row.setAttribute("data-number", ticket.number);
    row.setAttribute("data-letters", ticket.letters);

    var cell = function (className) {
      var td = document.createElement("td");
      if (className) {
        td.className = className;
      }
      row.appendChild(td);
      return td;
    };

    cell().textContent = ticket.date;
    var mini = cell("slots-mini");
    ticket.rows.forEach(function (line, i) {
      if (i > 0) {
        mini.appendChild(document.createElement("br"));
      }
      mini.appendChild(document.createTextNode(line));
    });
    cell().textContent = ticket.price;
    cell().textContent = ticket.payout;
    cell(ticket.isWin ? "casino-credit" : "casino-debit").textContent = ticket.net;
    var verify = document.createElement("button");
    verify.type = "button";
    verify.className = "link lottery-verify-ticket";
    verify.textContent = "проверить";
    cell().appendChild(verify);

    return row;
  }

  priceInput.addEventListener("input", renderControls);
  root.querySelectorAll(".lottery-count").forEach(function (button) {
    button.addEventListener("click", function () {
      if (!busy) {
        count = parseInt(button.getAttribute("data-count"), 10);
        renderControls();
      }
    });
  });

  // "открыть всё" lets a coin scratch every ticket at once.
  revealButton.addEventListener("click", function () {
    if (revealButton.disabled) {
      return;
    }
    var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduceMotion) {
      tickets.forEach(function (ticket) { ticket.revealAll(); });
      return;
    }
    revealButton.disabled = true;
    var left = tickets.length;
    tickets.forEach(function (ticket, i) {
      setTimeout(function () {
        ticket.autoReveal(function () {
          if (--left === 0) {
            revealButton.disabled = false;
          }
        });
      }, i * AUTO_STAGGER_MS);
    });
  });

  buyButton.addEventListener("click", function () {
    var cost = price() * count;
    if (busy || cost === 0) {
      return;
    }
    if (cost > balance) {
      showErrorPopup("Не хватает денег на балансе");
      return;
    }

    busy = true;
    renderControls();
    casinoShowBalance(root, balance - cost);
    field("result").textContent = "";
    var placeholders = [];
    for (var i = 0; i < count; i++) {
      placeholders.push(null);
    }
    layout(placeholders, false);

    fetch(root.getAttribute("data-buy-url"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ seedHash: seedHash, clientSeed: clientSeedInput.value, price: price(), count: count })
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.nextSeedHash) {
          seedHash = json.nextSeedHash;
          field("seedHash").textContent = seedHash;
        }
        if (json.error) {
          throw new Error(json.error);
        }

        if (json.tickets.length !== tickets.length) {
          layout(json.tickets.map(function () { return null; }), false); // a replayed purchase of another size
        }
        json.tickets.forEach(function (view, i) { tickets[i].show(view); });
        purchase = json;
        if (!customClientSeed) {
          clientSeedInput.value = casinoRandomClientSeed();
        }
        renderControls();
      })
      .catch(function (error) {
        busy = false;
        casinoShowBalance(root, balance);
        layout([null], false);
        renderControls();
        showErrorPopup(error && error.message ? error.message : "Не удалось купить билеты");
      });
  });

  clientSeedInput.value = casinoRandomClientSeed();
  clientSeedInput.addEventListener("input", function () {
    customClientSeed = true;
  });
  root.querySelector('[data-action="new-client-seed"]').addEventListener("click", function () {
    clientSeedInput.value = casinoRandomClientSeed();
    customClientSeed = false;
  });

  // --- verifier: the same algorithm as casino/lottery.go ---

  function stream(serverSeed, message) {
    var block = 0, view = null, offset = 0;
    function next() {
      if (view && offset + 4 <= view.byteLength) {
        var value = view.getUint32(offset);
        offset += 4;
        return Promise.resolve(value);
      }
      return casinoHmac(serverSeed, message(block++)).then(function (digest) {
        view = digest;
        offset = 0;
        return next();
      });
    }
    function below(n) {
      var acceptBelow = Math.floor(4294967296 / n) * n;
      return next().then(function (value) {
        return value < acceptBelow ? value % n : below(n);
      });
    }
    return below;
  }

  function computeTicket(serverSeed, clientSeed) {
    var numberBelow = stream(serverSeed, function (block) { return block === 0 ? clientSeed : clientSeed + ":" + block; });
    return numberBelow(10000).then(function (number) {
      var prize = null, upTo = 0;
      for (var i = 0; i < PRIZES.length; i++) {
        upTo += PRIZES[i][2];
        if (number < upTo) {
          prize = PRIZES[i];
          break;
        }
      }

      var below = stream(serverSeed, function (block) { return clientSeed + ":cells:" + block; });
      var pool = [];
      "JDLCBXZ".split("").forEach(function (symbol) {
        if (!(prize && symbol === prize[0])) {
          pool.push(symbol, symbol);
        }
      });
      var picks = prize ? 6 : 9;
      var chain = Promise.resolve();
      for (var p = 0; p < picks; p++) {
        (function (i) {
          chain = chain.then(function () { return below(pool.length - i); }).then(function (offset) {
            var j = i + offset, swap = pool[i];
            pool[i] = pool[j];
            pool[j] = swap;
          });
        })(p);
      }
      var cells;
      chain = chain.then(function () {
        cells = (prize ? [prize[0], prize[0], prize[0]] : []).concat(pool.slice(0, picks));
      });
      for (var s = 8; s > 0; s--) {
        (function (i) {
          chain = chain.then(function () { return below(i + 1); }).then(function (j) {
            var swap = cells[i];
            cells[i] = cells[j];
            cells[j] = swap;
          });
        })(s);
      }
      return chain.then(function () {
        return { number: number, letters: cells.join(""), multiplier: prize ? prize[1] : 0, symbol: prize ? prize[0] : "" };
      });
    });
  }

  function ticketClientSeed(clientSeed, index) {
    return index > 0 ? clientSeed + "#" + index : clientSeed;
  }

  var verifyInputs = {
    serverSeed: root.querySelector('input[name="verifyServerSeed"]'),
    serverSeedHash: root.querySelector('input[name="verifyServerSeedHash"]'),
    clientSeed: root.querySelector('input[name="verifyClientSeed"]'),
    index: root.querySelector('input[name="verifyIndex"]'),
    number: root.querySelector('input[name="verifyNumber"]')
  };
  var expectedLetters = "";

  function lettersToEmoji(letters) {
    return letters.split("").map(function (letter) { return SYMBOLS[letter] || letter; }).join("");
  }

  function verify() {
    casinoFillCode(root);
    var out = field("verifyResult");
    if (!window.crypto || !crypto.subtle) {
      out.textContent = "Проверка в браузере работает только по https";
      return;
    }

    var expectedHash = verifyInputs.serverSeedHash.value.trim().toLowerCase();
    var expectedNumber = verifyInputs.number.value === "" ? null : parseInt(verifyInputs.number.value, 10);
    var index = parseInt(verifyInputs.index.value, 10) || 0;

    Promise.all([
      casinoSha256Hex(verifyInputs.serverSeed.value),
      computeTicket(verifyInputs.serverSeed.value, ticketClientSeed(verifyInputs.clientSeed.value, index))
    ]).then(function (results) {
      var ticket = results[1];
      var hashOk = results[0] === expectedHash;
      var numberOk = expectedNumber === null || ticket.number === expectedNumber;
      var lettersOk = expectedLetters === "" || ticket.letters === expectedLetters;
      var prize = ticket.multiplier ? lettersToEmoji(ticket.symbol + ticket.symbol + ticket.symbol) + " ×" + ticket.multiplier : "без приза";
      out.textContent =
        (hashOk ? "✅ хеш совпал" : "❌ хеш не совпал: " + results[0]) +
        " · билет № " + ticket.number + (expectedNumber === null ? "" : (numberOk ? " ✅" : " ❌ записан № " + expectedNumber)) +
        " · " + prize +
        " · раскладка " + lettersToEmoji(ticket.letters) + (expectedLetters === "" ? "" : (lettersOk ? " ✅" : " ❌"));
      out.className = "roulette-verify-result " + (hashOk && numberOk && lettersOk ? "casino-credit" : "casino-debit");
    });
  }

  root.querySelector('[data-action="verify"]').addEventListener("click", function () {
    expectedLetters = "";
    verify();
  });

  field("history").addEventListener("click", function (event) {
    var button = event.target.closest(".lottery-verify-ticket");
    if (!button) {
      return;
    }
    var row = button.closest("tr");
    verifyInputs.serverSeed.value = row.getAttribute("data-server-seed");
    verifyInputs.serverSeedHash.value = row.getAttribute("data-server-seed-hash");
    verifyInputs.clientSeed.value = row.getAttribute("data-client-seed");
    verifyInputs.index.value = row.getAttribute("data-index") || "0";
    verifyInputs.number.value = row.getAttribute("data-number");
    expectedLetters = row.getAttribute("data-letters");
    var details = root.querySelector(".roulette-fairness");
    details.open = true;
    details.scrollIntoView({ behavior: "smooth", block: "start" });
    verify();
  });

  // Until the first purchase, show the latest one, opened.
  var rows = field("history").querySelectorAll("tr");
  var latestHash = rows.length ? rows[0].getAttribute("data-server-seed-hash") : null;
  var latest = [];
  rows.forEach(function (row) {
    if (row.getAttribute("data-server-seed-hash") === latestHash) {
      latest.unshift({ cells: row.getAttribute("data-letters").split("").map(function (letter) { return SYMBOLS[letter]; }) });
    }
  });
  layout(latest.length ? latest : [null], latest.length > 0);
  window.addEventListener("resize", function () {
    tickets.forEach(function (ticket) {
      if (ticket.scratchable()) {
        ticket.cover();
      }
    });
  });
  renderControls();
})();

// Crypto desk: buy and sell at the price the server fetches at trade time;
// the prices shown refresh every 15 seconds while the page is open.
(function () {
  var root = document.querySelector("[data-crypto]");
  if (!root) {
    return;
  }

  var balance = parseInt(root.getAttribute("data-balance"), 10) || 0;
  var busy = false;
  document.addEventListener("casino-balance", function (event) { balance = event.detail; });

  function requestId() {
    return casinoRandomClientSeed();
  }

  function fieldOf(block, name) {
    return block.querySelector('[data-field="' + name + '"]');
  }

  function showCoin(block, coin) {
    fieldOf(block, "usd").textContent = coin.available ? coin.usd : "недоступен";
    fieldOf(block, "perCoin").textContent = coin.available ? coin.perCoin : "—";
    fieldOf(block, "held").textContent = coin.held;
    fieldOf(block, "value").textContent = coin.available ? coin.value : "—";
    block.setAttribute("data-held-units", coin.heldUnits);
  }

  function refreshPrices() {
    fetch(root.getAttribute("data-prices-url"), { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        (json.coins || []).forEach(function (coin) {
          var block = root.querySelector('.crypto-coin[data-symbol="' + coin.symbol + '"]');
          if (block) {
            showCoin(block, coin);
          }
        });
      })
      .catch(function () {});
  }

  function tradeRow(trade) {
    var row = document.createElement("tr");
    [trade.date, trade.side + " " + trade.symbol, trade.coins].forEach(function (text) {
      var td = document.createElement("td");
      td.textContent = text;
      row.appendChild(td);
    });
    var money = document.createElement("td");
    money.className = trade.isBuy ? "casino-debit" : "casino-credit";
    money.textContent = (trade.isBuy ? "−" : "+") + trade.money;
    row.appendChild(money);
    var price = document.createElement("td");
    price.textContent = trade.price;
    row.appendChild(price);
    return row;
  }

  function trade(block, body) {
    if (busy) {
      return;
    }
    busy = true;
    root.querySelectorAll(".crypto-coin button").forEach(function (button) { button.disabled = true; });
    body.requestId = requestId();
    body.symbol = block.getAttribute("data-symbol");

    fetch(root.getAttribute("data-trade-url"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.error) {
          throw new Error(json.error);
        }
        var gained = json.balanceRaw > balance;
        balance = json.balanceRaw;
        casinoShowBalance(root, balance, gained ? "win" : "loss");
        fieldOf(block, "held").textContent = json.held;
        block.setAttribute("data-held-units", json.heldUnits);
        root.querySelector('[data-field="history"]').insertBefore(tradeRow(json.trade), root.querySelector('[data-field="history"]').firstChild);
        root.querySelector(".roulette-history-empty").hidden = true;
        block.querySelector('input[name="amount"]').value = "";
        refreshPrices();
        document.dispatchEvent(new CustomEvent("casino-crypto-trade", { detail: json.trade.symbol }));
      })
      .catch(function (error) {
        showErrorPopup(error && error.message ? error.message : "Не удалось провести сделку");
      })
      .then(function () {
        busy = false;
        root.querySelectorAll(".crypto-coin button").forEach(function (button) { button.disabled = false; });
      });
  }

  root.querySelectorAll(".crypto-coin").forEach(function (block) {
    block.querySelector('[data-action="buy"]').addEventListener("click", function () {
      var money = parseInt(block.querySelector('input[name="money"]').value, 10);
      if (!(money >= 1)) {
        showErrorPopup("Сумма — целое число от 1");
        return;
      }
      if (money > balance) {
        showErrorPopup("Не хватает денег на балансе");
        return;
      }
      trade(block, { side: "buy", money: money });
    });
    block.querySelector('[data-action="sell"]').addEventListener("click", function () {
      var amount = block.querySelector('input[name="amount"]').value.trim();
      if (amount === "") {
        showErrorPopup("Укажите, сколько монет продать");
        return;
      }
      trade(block, { side: "sell", amount: amount });
    });
    block.querySelector('[data-action="sell-all"]').addEventListener("click", function () {
      if (!(parseInt(block.getAttribute("data-held-units"), 10) > 0)) {
        showErrorPopup("Продавать нечего");
        return;
      }
      trade(block, { side: "sell", all: true });
    });
  });

  setInterval(function () {
    if (!document.hidden) {
      refreshPrices();
    }
  }, 15000);
})();

// Crypto price chart: a coin's closing prices over a day, week or month,
// with the viewer's own trades marked (▲ buy, ▼ sell).
(function () {
  var block = document.querySelector(".crypto-chart-block");
  if (!block) {
    return;
  }

  var svg = block.querySelector(".budget-chart-svg");
  var tooltip = block.querySelector(".budget-chart-tooltip");
  var canvas = block.querySelector(".budget-chart-canvas");
  var changeField = block.querySelector('[data-field="chartChange"]');

  var themeStyle = getComputedStyle(document.documentElement);
  var themeBg = (themeStyle.getPropertyValue("--bg") || "#0a0d0a").trim();
  var themeAccent = (themeStyle.getPropertyValue("--accent") || "#39ff8f").trim();
  var themeSuccess = (themeStyle.getPropertyValue("--success") || "#39ff8f").trim();
  var themeDanger = (themeStyle.getPropertyValue("--danger") || "#ff5f5f").trim();
  var themeWarn = (themeStyle.getPropertyValue("--warn") || "#e8c547").trim();

  var width = 760;
  var height = 280;
  var padding = { top: 12, right: 12, bottom: 28, left: 72 };
  var plotWidth = width - padding.left - padding.right;
  var plotHeight = height - padding.bottom - padding.top;
  var mskOffsetMs = 3 * 60 * 60 * 1000;

  var symbol = block.querySelector("[data-chart-symbol]").getAttribute("data-chart-symbol");
  var range = "day";
  var chart = null;
  // live[symbol]: the live prices the hour chart has got so far, kept to
  // draw the minutes since the last candle.
  var live = {};
  var LIVE_REFRESH_MS = 5000;
  var scaleX = null;
  var scaleY = null;
  var loading = 0;

  function message(text, color) {
    svg.innerHTML = '<text x="' + (width / 2) + '" y="' + (height / 2) + '" text-anchor="middle" fill="' + color + '" opacity="0.8">' + text + "</text>";
    changeField.textContent = "";
  }

  function mskDate(ms) {
    return new Date(ms + mskOffsetMs);
  }

  function timeLabel(ms) {
    var d = mskDate(ms);
    if (range === "day" || range === "hour") {
      return pad2(d.getUTCHours()) + ":" + pad2(d.getUTCMinutes());
    }
    return pad2(d.getUTCDate()) + "." + pad2(d.getUTCMonth() + 1);
  }

  function fullTimeLabel(ms) {
    var d = mskDate(ms);
    return pad2(d.getUTCDate()) + "." + pad2(d.getUTCMonth() + 1) + " " + pad2(d.getUTCHours()) + ":" + pad2(d.getUTCMinutes());
  }

  // usd: "$49 696.04", or four decimals for coins under $100.
  function usd(price) {
    var decimals = price >= 100 ? 2 : 4;
    var parts = price.toFixed(decimals).split(".");
    return "$" + casinoGroupThousands(parts[0]) + "." + parts[1];
  }

  function usdAxis(price) {
    if (price >= 1000) {
      return "$" + casinoGroupThousands(Math.round(price));
    }
    return "$" + price.toFixed(price >= 100 ? 1 : 3);
  }

  function triangle(x, y, up, color) {
    var s = 6;
    var points = up
      ? [x, y - s, x - s, y + s, x + s, y + s]
      : [x, y + s, x - s, y - s, x + s, y - s];
    return '<polygon points="' + points.join(",") + '" fill="' + color + '" stroke="' + themeBg + '" stroke-width="1" />';
  }

  function render() {
    var points = chart.points;
    if (points.length < 2) {
      message("нет данных за этот период", "currentColor");
      return;
    }

    var prices = points.map(function (point) { return point.price; });
    chart.trades.forEach(function (trade) { prices.push(trade.price); });
    var positions = chart.positions || [];
    positions.forEach(function (position) { prices.push(position.entry); });
    var optionBets = chart.options || [];
    optionBets.forEach(function (bet) { prices.push(bet.threshold); });
    var minValue = Math.min.apply(null, prices);
    var maxValue = Math.max.apply(null, prices);
    // A liquidation level joins the scale only when it's near: a far one
    // would flatten the price line, so it shows as a label at the edge.
    var span = (maxValue - minValue) || maxValue * 0.02;
    positions.forEach(function (position) {
      if (position.liquidation >= minValue - span && position.liquidation <= maxValue + span) {
        minValue = Math.min(minValue, position.liquidation);
        maxValue = Math.max(maxValue, position.liquidation);
      }
    });
    var margin = (maxValue - minValue) * 0.08 || maxValue * 0.01;
    minValue -= margin;
    maxValue += margin;

    var from = points[0].t;
    var to = points[points.length - 1].t;
    scaleX = function (t) { return padding.left + (t - from) / (to - from) * plotWidth; };
    scaleY = function (value) { return height - padding.bottom - (value - minValue) / (maxValue - minValue) * plotHeight; };

    var parts = [];
    parts.push('<line x1="' + padding.left + '" y1="' + (height - padding.bottom) + '" x2="' + (width - padding.right) + '" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.3" />');
    for (var i = 0; i <= 4; i++) {
      var value = minValue + (maxValue - minValue) * i / 4;
      var yy = scaleY(value);
      parts.push('<line x1="' + padding.left + '" y1="' + yy + '" x2="' + (width - padding.right) + '" y2="' + yy + '" stroke="currentColor" opacity="0.2" stroke-dasharray="2,3" />');
      parts.push('<text x="' + (padding.left - 8) + '" y="' + yy + '" text-anchor="end" dominant-baseline="middle" font-size="11" fill="currentColor" opacity="0.6">' + usdAxis(value) + "</text>");
    }
    for (var j = 0; j <= 6; j++) {
      var t = from + (to - from) * j / 6;
      var anchor = j === 0 ? "start" : (j === 6 ? "end" : "middle");
      parts.push('<text x="' + scaleX(t) + '" y="' + (height - padding.bottom + 16) + '" text-anchor="' + anchor + '" font-size="11" fill="currentColor" opacity="0.6">' + timeLabel(t) + "</text>");
    }

    var first = points[0].price;
    var last = points[points.length - 1].price;
    var lineColor = last >= first ? themeSuccess : themeDanger;
    parts.push('<polyline points="' + points.map(function (point) { return scaleX(point.t) + "," + scaleY(point.price); }).join(" ") + '" fill="none" stroke="' + lineColor + '" stroke-width="2" />');

    chart.trades.forEach(function (trade) {
      if (trade.t >= from && trade.t <= to) {
        parts.push(triangle(scaleX(trade.t), scaleY(trade.price), trade.isBuy, trade.isBuy ? themeAccent : themeWarn));
      }
    });

    positions.forEach(function (position) {
      var x = scaleX(Math.max(from, Math.min(to, position.openedAt)));
      parts.push('<circle cx="' + x + '" cy="' + scaleY(position.entry) + '" r="5" fill="none" stroke="' + themeAccent + '" stroke-width="2" />');
      var label = "💥 " + position.label + " " + usd(position.liquidation);
      if (position.liquidation >= minValue && position.liquidation <= maxValue) {
        var ly = scaleY(position.liquidation);
        parts.push('<line x1="' + padding.left + '" y1="' + ly + '" x2="' + (width - padding.right) + '" y2="' + ly + '" stroke="' + themeDanger + '" stroke-dasharray="6,4" opacity="0.8" />');
        parts.push('<text x="' + (width - padding.right - 4) + '" y="' + (ly - 4) + '" text-anchor="end" font-size="11" fill="' + themeDanger + '">' + label + "</text>");
      } else {
        var above = position.liquidation > maxValue;
        parts.push('<text x="' + (width - padding.right - 4) + '" y="' + (above ? padding.top + 10 : height - padding.bottom - 4) + '" text-anchor="end" font-size="11" fill="' + themeDanger + '">' + label + (above ? " ↑" : " ↓") + "</text>");
      }
    });

    // A running option bet: the line its price has to pass.
    optionBets.forEach(function (bet) {
      var oy = scaleY(bet.threshold);
      parts.push('<line x1="' + padding.left + '" y1="' + oy + '" x2="' + (width - padding.right) + '" y2="' + oy + '" stroke="' + themeWarn + '" stroke-dasharray="3,3" opacity="0.9" />');
      parts.push('<text x="' + (padding.left + 4) + '" y="' + (bet.isUp ? oy - 4 : oy + 12) + '" font-size="11" fill="' + themeWarn + '">' + bet.label + " " + usd(bet.threshold) + "</text>");
    });

    parts.push('<g class="hover-guide" style="display:none"><line class="hover-line" x1="0" y1="' + padding.top + '" x2="0" y2="' + (height - padding.bottom) + '" stroke="currentColor" opacity="0.5" stroke-dasharray="3,3" />' +
      '<circle class="hover-dot" r="4" fill="' + lineColor + '" stroke="' + themeBg + '" stroke-width="1.5" /></g>');
    parts.push('<rect class="hover-capture" x="' + padding.left + '" y="' + padding.top + '" width="' + plotWidth + '" height="' + plotHeight + '" fill="transparent" />');
    svg.innerHTML = parts.join("");

    var change = (last - first) / first * 100;
    changeField.textContent = usd(last) + " · " + (change >= 0 ? "+" : "−") + Math.abs(change).toFixed(2) + "% за " + { hour: "час", day: "сутки", week: "неделю", month: "месяц" }[range];
    changeField.className = "hint " + (change >= 0 ? "casino-credit" : "casino-debit");

    var capture = svg.querySelector(".hover-capture");
    capture.addEventListener("mousemove", function (event) { onHover(event, from, to); });
    capture.addEventListener("mouseleave", onLeave);
  }

  function onHover(event, from, to) {
    var svgPoint = svg.createSVGPoint();
    svgPoint.x = event.clientX;
    svgPoint.y = event.clientY;
    var ctm = svg.getScreenCTM();
    if (!ctm) {
      return;
    }
    var local = svgPoint.matrixTransform(ctm.inverse());
    var targetT = from + (local.x - padding.left) / plotWidth * (to - from);

    var nearest = chart.points[0];
    chart.points.forEach(function (point) {
      if (Math.abs(point.t - targetT) < Math.abs(nearest.t - targetT)) {
        nearest = point;
      }
    });

    var guide = svg.querySelector(".hover-guide");
    guide.style.display = "";
    guide.querySelector(".hover-line").setAttribute("x1", scaleX(nearest.t));
    guide.querySelector(".hover-line").setAttribute("x2", scaleX(nearest.t));
    guide.querySelector(".hover-dot").setAttribute("cx", scaleX(nearest.t));
    guide.querySelector(".hover-dot").setAttribute("cy", scaleY(nearest.price));

    // A trade within a few pixels of the cursor shows in the tooltip too.
    var pixel = (to - from) / plotWidth;
    var near = chart.trades.filter(function (trade) { return Math.abs(trade.t - targetT) <= 8 * pixel; });

    tooltip.textContent = "";
    var head = document.createElement("div");
    head.className = "budget-chart-tooltip-time";
    head.textContent = fullTimeLabel(nearest.t) + " МСК";
    tooltip.appendChild(head);
    var row = document.createElement("div");
    row.className = "budget-chart-tooltip-row";
    row.textContent = usd(nearest.price);
    tooltip.appendChild(row);
    near.forEach(function (trade) {
      var line = document.createElement("div");
      line.className = "budget-chart-tooltip-row";
      line.textContent = (trade.isBuy ? "▲ купили " : "▼ продали ") + trade.coins + " " + symbol + " за " + trade.money + "💵";
      tooltip.appendChild(line);
    });
    tooltip.hidden = false;

    var canvasRect = canvas.getBoundingClientRect();
    var left = event.clientX - canvasRect.left + 12;
    if (left + tooltip.offsetWidth > canvasRect.width) {
      left = event.clientX - canvasRect.left - tooltip.offsetWidth - 12;
    }
    tooltip.style.left = left + "px";
    tooltip.style.top = (event.clientY - canvasRect.top - 10) + "px";
  }

  function onLeave() {
    var guide = svg.querySelector(".hover-guide");
    if (guide) {
      guide.style.display = "none";
    }
    tooltip.hidden = true;
  }

  function load() {
    var request = ++loading;
    fetch(block.getAttribute("data-chart-url") + "?symbol=" + encodeURIComponent(symbol) + "&range=" + range, { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (request !== loading) {
          return; // a newer choice is already loading
        }
        if (json.error) {
          message(json.error, themeDanger);
          return;
        }
        chart = json;
        chart.points = withLivePoints(json.points);
        render();
      })
      .catch(function () {
        if (request === loading) {
          message("не удалось загрузить график", themeDanger);
        }
      });
  }

  // withLivePoints: the candles, then every live price seen since the last
  // one (this hour, this coin) — a live price each refresh adds up to a
  // line through the minutes no candle covers yet.
  function withLivePoints(points) {
    var candles = points.filter(function (point) { return !point.live; });
    var current = points.filter(function (point) { return point.live; });
    var trail = live[symbol] || [];
    current.forEach(function (point) {
      if (!trail.length || trail[trail.length - 1].t < point.t) {
        trail.push(point);
      }
    });
    var lastCandle = candles.length ? candles[candles.length - 1].t : 0;
    var hourAgo = Date.now() - 60 * 60 * 1000;
    trail = trail.filter(function (point) { return point.t > lastCandle && point.t > hourAgo; });
    live[symbol] = trail;
    return candles.concat(trail);
  }

  function choose(attribute, value) {
    block.querySelectorAll("[" + attribute + "]").forEach(function (button) {
      button.classList.toggle("selected", button.getAttribute(attribute) === value);
    });
  }

  // The hour chart follows the price: a refresh every 5 s while the page
  // is in view — not while the cursor reads a point off it.
  setInterval(function () {
    if (range === "hour" && !document.hidden && tooltip.hidden) {
      load();
    }
  }, LIVE_REFRESH_MS);

  block.querySelectorAll("[data-chart-symbol]").forEach(function (button) {
    button.addEventListener("click", function () {
      symbol = button.getAttribute("data-chart-symbol");
      choose("data-chart-symbol", symbol);
      load();
    });
  });
  block.querySelectorAll("[data-chart-range]").forEach(function (button) {
    button.addEventListener("click", function () {
      range = button.getAttribute("data-chart-range");
      choose("data-chart-range", range);
      load();
    });
  });

  // A trade of the charted coin shows up on the chart right away.
  document.addEventListener("casino-crypto-trade", function (event) {
    if (event.detail === symbol) {
      load();
    }
  });

  load();
})();

// Leveraged positions: open, watch and close them. Opening and closing go
// at a price the server fetches right then; the list refreshes every 5 s
// while the page is open.
(function () {
  var root = document.querySelector("[data-leverage]");
  if (!root) {
    return;
  }
  var page = document.querySelector("[data-crypto]");

  var symbol = root.querySelector("[data-leverage-symbol]").getAttribute("data-leverage-symbol");
  var side = "long";
  var leverage = 2;
  var busy = false;

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var marginInput = root.querySelector('input[name="margin"]');
  var openButton = root.querySelector('[data-action="open"]');

  function margin() {
    var value = parseInt(marginInput.value, 10);
    return value >= 1 ? value : 0;
  }

  function renderForm() {
    var notional = margin() * leverage;
    field("notional").textContent = casinoGroupThousands(notional);
    field("fee").textContent = casinoGroupThousands(Math.ceil(notional / 1000));
    openButton.disabled = busy || margin() === 0;
  }

  function choose(attribute, value) {
    root.querySelectorAll("[" + attribute + "]").forEach(function (button) {
      button.classList.toggle("selected", button.getAttribute(attribute) === String(value));
    });
  }

  function cell(row, text, className) {
    var td = document.createElement("td");
    if (className) {
      td.className = className;
    }
    if (text !== null) {
      td.textContent = text;
    }
    row.appendChild(td);
    return td;
  }

  function positionLabel(position) {
    return (position.isLong ? "▲ " : "▼ ") + position.side + " " + position.symbol + " ×" + position.leverage;
  }

  function renderList(json) {
    var open = field("openPositions");
    open.textContent = "";
    json.open.forEach(function (position) {
      var row = document.createElement("tr");
      cell(row, positionLabel(position), "nowrap");
      cell(row, position.margin + "💵", "nowrap");
      cell(row, position.entry);
      cell(row, position.current || "—");
      cell(row, position.liquidation, "casino-debit");
      var pnl = cell(row, position.pnl ? position.pnl + "💵 " + position.pnlPercent : "—", position.isProfit ? "casino-credit" : "casino-debit");
      // What closing now puts on the balance — fees and funding already
      // taken off, as is the P&L above — then, smaller, what was taken.
      if (position.payout) {
        var payout = document.createElement("div");
        payout.className = "leverage-payout";
        payout.textContent = "на руки " + position.payout + "💵";
        pnl.appendChild(payout);
      }
      var costs = document.createElement("div");
      costs.className = "hint leverage-costs";
      costs.textContent = "учтено: комиссии " + position.openFee + " + " + position.closeFee + " · удержание " + position.funding;
      costs.title = "комиссия за открытие (уже уплачена) + за закрытие, удержание за время позиции";
      pnl.appendChild(costs);
      var close = document.createElement("button");
      close.type = "button";
      close.className = "btn";
      close.textContent = "закрыть";
      close.title = position.payout ? "на руки " + position.payout + "💵" : "";
      close.addEventListener("click", function () { closePosition(position.id, close); });
      cell(row, null).appendChild(close);
      open.appendChild(row);
    });
    field("noOpen").hidden = json.open.length > 0;

    var closed = field("closedPositions");
    closed.textContent = "";
    json.history.forEach(function (position) {
      var row = document.createElement("tr");
      cell(row, positionLabel(position), "nowrap");
      cell(row, position.margin + "💵");
      cell(row, position.entry + " → " + position.exit, "nowrap");
      cell(row, position.pnl + "💵 " + position.pnlPercent, position.isProfit ? "casino-credit" : "casino-debit");
      cell(row, position.status === "ликвидирована" ? "💥 " + position.status : position.status);
      cell(row, position.closed);
      closed.appendChild(row);
    });
    field("noClosed").hidden = json.history.length > 0;
  }

  function refresh() {
    return fetch(root.getAttribute("data-list-url"), { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (!json.error) {
          renderList(json);
        }
      })
      .catch(function () {});
  }

  function settled(json, flash) {
    casinoShowBalance(page, json.balanceRaw, flash);
    document.dispatchEvent(new CustomEvent("casino-balance", { detail: json.balanceRaw }));
    document.dispatchEvent(new CustomEvent("casino-crypto-trade", { detail: json.position.symbol }));
    return refresh();
  }

  function post(url, body) {
    return fetch(url, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.error) {
          throw new Error(json.error);
        }
        return json;
      });
  }

  function closePosition(id, button) {
    button.disabled = true;
    post(root.getAttribute("data-close-url"), { positionId: id })
      .then(function (json) { return settled(json, json.position.isProfit ? "win" : "loss"); })
      .catch(function (error) {
        button.disabled = false;
        showErrorPopup(error && error.message ? error.message : "Не удалось закрыть позицию");
        refresh();
      });
  }

  openButton.addEventListener("click", function () {
    if (busy || margin() === 0) {
      return;
    }
    busy = true;
    renderForm();
    post(root.getAttribute("data-open-url"), { requestId: casinoRandomClientSeed(), symbol: symbol, side: side, leverage: leverage, margin: margin() })
      .then(function (json) { return settled(json, "loss"); })
      .catch(function (error) {
        showErrorPopup(error && error.message ? error.message : "Не удалось открыть позицию");
      })
      .then(function () {
        busy = false;
        renderForm();
      });
  });

  root.querySelectorAll("[data-leverage-symbol]").forEach(function (button) {
    button.addEventListener("click", function () {
      symbol = button.getAttribute("data-leverage-symbol");
      choose("data-leverage-symbol", symbol);
    });
  });
  root.querySelectorAll("[data-leverage-side]").forEach(function (button) {
    button.addEventListener("click", function () {
      side = button.getAttribute("data-leverage-side");
      choose("data-leverage-side", side);
    });
  });
  root.querySelectorAll("[data-leverage]").forEach(function (button) {
    button.addEventListener("click", function () {
      leverage = parseInt(button.getAttribute("data-leverage"), 10);
      choose("data-leverage", leverage);
      renderForm();
    });
  });
  marginInput.addEventListener("input", renderForm);

  renderForm();
  refresh();
  setInterval(function () {
    if (!document.hidden) {
      refresh();
    }
  }, 5000);
})();

// Bingo: cards, balls rolling out one by one, and the in-browser game
// verifier. The server plays the whole game at once; the page only shows
// it ball by ball.
(function () {
  var root = document.querySelector("[data-bingo]");
  if (!root) {
    return;
  }

  var PAYOUTS = JSON.parse(root.getAttribute("data-payouts")); // [lines, multiplier], ascending
  var LETTERS = "BINGO";
  var FREE = 12;
  var LINES = [];
  (function () {
    var r, c, line;
    for (r = 0; r < 5; r++) {
      line = [];
      for (c = 0; c < 5; c++) {
        line.push(r * 5 + c);
      }
      LINES.push(line);
    }
    for (c = 0; c < 5; c++) {
      line = [];
      for (r = 0; r < 5; r++) {
        line.push(r * 5 + c);
      }
      LINES.push(line);
    }
    LINES.push([0, 6, 12, 18, 24], [4, 8, 12, 16, 20]);
  })();
  var STEP_MS = 300; // between balls
  var TEASE_MS = 700; // …while some card is one number away from a line

  var balance = parseInt(root.getAttribute("data-balance"), 10) || 0;
  var seedHash = root.getAttribute("data-seed-hash");
  var count = 1;
  var busy = false;
  var skipping = false;
  var customClientSeed = false;
  var cards = []; // on screen: { el, cells: [25 elements], numbers: [25], marked: [25 bools], lines: {index: true} }

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var priceInput = root.querySelector('input[name="price"]');
  var clientSeedInput = root.querySelector('input[name="clientSeed"]');
  var playButton = root.querySelector('[data-action="play"]');
  var skipButton = root.querySelector('[data-action="skip"]');

  function price() {
    var value = parseInt(priceInput.value, 10);
    return value >= 1 ? value : 0;
  }

  function multiplier(lines) {
    var result = 0;
    PAYOUTS.forEach(function (row) {
      if (lines >= row[0]) {
        result = row[1];
      }
    });
    return result;
  }

  function ballLabel(number) {
    return LETTERS.charAt(Math.floor((number - 1) / 15)) + number;
  }

  function renderControls() {
    field("total").textContent = casinoGroupThousands(price() * count);
    playButton.disabled = busy || price() === 0;
    skipButton.hidden = !busy || skipping;
    root.querySelectorAll(".bingo-count").forEach(function (button) {
      button.classList.toggle("selected", parseInt(button.getAttribute("data-count"), 10) === count);
      button.disabled = busy;
    });
  }

  // --- cards ---

  // layout puts the cards on screen: numbers (25 each) or null for a
  // blank card.
  function layout(cardNumbers) {
    var container = field("cards");
    container.textContent = "";
    container.classList.toggle("bingo-many", cardNumbers.length > 2);
    cards = cardNumbers.map(function (numbers) {
      var card = { el: document.createElement("div"), cells: [], numbers: numbers, marked: [], lines: {} };
      card.el.className = "bingo-card";
      var grid = document.createElement("div");
      grid.className = "bingo-grid";
      LETTERS.split("").forEach(function (letter, column) {
        var head = document.createElement("div");
        head.className = "bingo-head bingo-col-" + column;
        head.textContent = letter;
        grid.appendChild(head);
      });
      for (var i = 0; i < 25; i++) {
        var cell = document.createElement("div");
        cell.className = "bingo-cell";
        if (i === FREE) {
          cell.textContent = "★";
          cell.classList.add("bingo-free", "bingo-marked");
        } else {
          cell.textContent = numbers ? numbers[i] : "";
        }
        grid.appendChild(cell);
        card.cells.push(cell);
        card.marked.push(i === FREE);
      }
      card.el.appendChild(grid);
      container.appendChild(card.el);
      return card;
    });
  }

  // mark marks number on every card; returns whether a line was completed.
  function mark(number, animate) {
    var completed = false;
    cards.forEach(function (card) {
      if (!card.numbers) {
        return;
      }
      var index = card.numbers.indexOf(number);
      if (index < 0 || index === FREE) {
        return;
      }
      card.marked[index] = true;
      card.cells[index].classList.add("bingo-marked");
      if (animate) {
        card.cells[index].classList.add("bingo-pop");
      }
      LINES.forEach(function (line, lineIndex) {
        if (card.lines[lineIndex] || !line.every(function (i) { return card.marked[i]; })) {
          return;
        }
        card.lines[lineIndex] = true;
        completed = true;
        line.forEach(function (i) { card.cells[i].classList.add("bingo-line"); });
      });
    });
    return completed;
  }

  // markNear highlights every cell that alone stands between a card and
  // a new line; returns whether there is one.
  function markNear() {
    var any = false;
    cards.forEach(function (card) {
      card.cells.forEach(function (cell) { cell.classList.remove("bingo-near"); });
      if (!card.numbers) {
        return;
      }
      LINES.forEach(function (line, lineIndex) {
        if (card.lines[lineIndex]) {
          return;
        }
        var missing = line.filter(function (i) { return !card.marked[i]; });
        if (missing.length === 1) {
          card.cells[missing[0]].classList.add("bingo-near");
          any = true;
        }
      });
    });
    return any;
  }

  // column: 0 for B … 4 for O — each has its colour (.bingo-col-N).
  function column(number) {
    return Math.floor((number - 1) / 15);
  }

  // showBall: the letter small on top, the number big — on a ball in its
  // column's colour, like a real one.
  function showBall(number) {
    var ball = field("ball");
    ball.textContent = "";
    ball.className = "bingo-ball bingo-ball-current" + (number ? " bingo-col-" + column(number) : "");
    if (number) {
      var letter = document.createElement("span");
      letter.className = "bingo-ball-letter";
      letter.textContent = LETTERS.charAt(column(number));
      var digits = document.createElement("span");
      digits.className = "bingo-ball-number";
      digits.textContent = number;
      ball.appendChild(letter);
      ball.appendChild(digits);
      ball.setAttribute("aria-label", ballLabel(number));
    } else {
      ball.textContent = "?";
    }
    if (number) {
      ball.offsetWidth; // restart the animation
      ball.classList.add("bingo-roll");
    }
  }

  function addChip(number) {
    var chip = document.createElement("span");
    chip.className = "bingo-chip bingo-col-" + column(number);
    chip.textContent = number;
    field("drawn").appendChild(chip);
  }

  function clearDraw() {
    field("drawn").textContent = "";
    field("counter").textContent = "0";
    showBall(0);
  }

  // showGame puts a finished game on screen at once.
  function showGame(game) {
    layout(game.cards);
    clearDraw();
    game.balls.forEach(function (number) {
      addChip(number);
      mark(number, false);
    });
    markNear();
    root.querySelectorAll(".bingo-near").forEach(function (cell) { cell.classList.remove("bingo-near"); });
    field("counter").textContent = game.balls.length;
    showBall(game.balls[game.balls.length - 1]);
  }

  function resultText(game) {
    var counts = game.lines.map(function (lines) { return lines.length; });
    var total = counts.reduce(function (a, b) { return a + b; }, 0);
    var label = total === 0 ? "без линий" : (counts.length > 1 ? "линии " + counts.join(" · ") : total + " " + linesWord(total));
    return label + (game.payoutRaw > 0 ? " — +" + casinoGroupThousands(game.payoutRaw) + "💵" : "");
  }

  function linesWord(n) {
    var mod10 = n % 10, mod100 = n % 100;
    if (mod10 === 1 && mod100 !== 11) {
      return "линия";
    }
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
      return "линии";
    }
    return "линий";
  }

  // --- a game ---

  function animate(json) {
    var game = json.game;
    layout(game.cards);
    clearDraw();
    var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    var i = 0;

    function step() {
      if (skipping || reduceMotion) {
        while (i < game.balls.length) {
          addChip(game.balls[i]);
          mark(game.balls[i], false);
          i++;
        }
        showBall(game.balls[game.balls.length - 1]);
        field("counter").textContent = game.balls.length;
        finish(json);
        return;
      }
      var number = game.balls[i++];
      showBall(number);
      addChip(number);
      mark(number, true);
      field("counter").textContent = i;
      var near = markNear();
      if (i >= game.balls.length) {
        finish(json);
        return;
      }
      setTimeout(step, near ? TEASE_MS : STEP_MS);
    }
    setTimeout(step, STEP_MS);
  }

  function finish(json) {
    root.querySelectorAll(".bingo-near").forEach(function (cell) { cell.classList.remove("bingo-near"); });
    var game = json.game;
    var result = field("result");
    result.textContent = resultText(game);
    result.className = "slots-result " + (game.isWin ? "casino-credit" : "casino-debit");
    cards.forEach(function (card, index) {
      card.el.classList.toggle("bingo-card-win", multiplier(game.lines[index].length) > 0);
    });

    balance = json.balanceRaw;
    casinoShowBalance(root, balance, game.isWin ? "win" : "loss");
    field("history").insertBefore(gameRow(game), field("history").firstChild);
    root.querySelector(".roulette-history-empty").hidden = true;
    busy = false;
    skipping = false;
    renderControls();
  }

  function gameRow(game) {
    var row = document.createElement("tr");
    row.setAttribute("data-game-id", game.id);
    row.setAttribute("data-server-seed", game.serverSeed);
    row.setAttribute("data-server-seed-hash", game.serverSeedHash);
    row.setAttribute("data-client-seed", game.clientSeed);
    row.setAttribute("data-count", game.count);
    row.setAttribute("data-balls", game.storedBalls);
    row.setAttribute("data-lines", game.storedLines);

    var cell = function (className) {
      var td = document.createElement("td");
      if (className) {
        td.className = className;
      }
      row.appendChild(td);
      return td;
    };
    cell().textContent = game.date;
    cell().textContent = game.lineCounts;
    cell().textContent = game.stake;
    cell().textContent = game.payout;
    cell(game.isWin ? "casino-credit" : "casino-debit").textContent = game.net;
    var verify = document.createElement("button");
    verify.type = "button";
    verify.className = "link bingo-verify-game";
    verify.textContent = "проверить";
    cell().appendChild(verify);

    return row;
  }

  priceInput.addEventListener("input", renderControls);
  root.querySelectorAll(".bingo-count").forEach(function (button) {
    button.addEventListener("click", function () {
      if (!busy) {
        count = parseInt(button.getAttribute("data-count"), 10);
        var blanks = [];
        for (var i = 0; i < count; i++) {
          blanks.push(null);
        }
        layout(blanks);
        clearDraw();
        field("result").textContent = "";
        renderControls();
      }
    });
  });

  skipButton.addEventListener("click", function () {
    skipping = true;
    renderControls();
  });

  playButton.addEventListener("click", function () {
    var cost = price() * count;
    if (busy || cost === 0) {
      return;
    }
    if (cost > balance) {
      showErrorPopup("Не хватает денег на балансе");
      return;
    }

    busy = true;
    skipping = false;
    renderControls();
    casinoShowBalance(root, balance - cost);
    field("result").textContent = "";

    fetch(root.getAttribute("data-play-url"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ seedHash: seedHash, clientSeed: clientSeedInput.value, price: price(), count: count })
    })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (json.nextSeedHash) {
          seedHash = json.nextSeedHash;
          field("seedHash").textContent = seedHash;
        }
        if (json.error) {
          throw new Error(json.error);
        }
        if (!customClientSeed) {
          clientSeedInput.value = casinoRandomClientSeed();
        }
        animate(json);
      })
      .catch(function (error) {
        busy = false;
        casinoShowBalance(root, balance);
        renderControls();
        showErrorPopup(error && error.message ? error.message : "Не удалось сыграть");
      });
  });

  clientSeedInput.value = casinoRandomClientSeed();
  clientSeedInput.addEventListener("input", function () {
    customClientSeed = true;
  });
  root.querySelector('[data-action="new-client-seed"]').addEventListener("click", function () {
    clientSeedInput.value = casinoRandomClientSeed();
    customClientSeed = false;
  });

  // --- verifier: the same algorithm as casino/bingo.go ---

  function stream(serverSeed, label) {
    var block = 0, view = null, offset = 0;
    function next() {
      if (view && offset + 4 <= view.byteLength) {
        var value = view.getUint32(offset);
        offset += 4;
        return Promise.resolve(value);
      }
      return casinoHmac(serverSeed, label + ":" + (block++)).then(function (digest) {
        view = digest;
        offset = 0;
        return next();
      });
    }
    function below(n) {
      var acceptBelow = Math.floor(4294967296 / n) * n;
      return next().then(function (value) {
        return value < acceptBelow ? value % n : below(n);
      });
    }
    return below;
  }

  // shuffle picks picks numbers of pool by a partial Fisher–Yates,
  // reading below; resolves to them in order.
  function shuffle(below, pool, picks) {
    var chain = Promise.resolve();
    for (var p = 0; p < picks; p++) {
      (function (i) {
        chain = chain.then(function () { return below(pool.length - i); }).then(function (offset) {
          var j = i + offset, swap = pool[i];
          pool[i] = pool[j];
          pool[j] = swap;
        });
      })(p);
    }
    return chain.then(function () { return pool.slice(0, picks); });
  }

  function computeBalls(serverSeed, clientSeed, draws) {
    var pool = [];
    for (var n = 1; n <= 75; n++) {
      pool.push(n);
    }
    return shuffle(stream(serverSeed, clientSeed + ":balls"), pool, draws);
  }

  function computeCard(serverSeed, clientSeed, index) {
    var below = stream(serverSeed, clientSeed + ":card:" + index);
    var cells = [];
    var chain = Promise.resolve();
    for (var c = 0; c < 5; c++) {
      (function (column) {
        chain = chain.then(function () {
          var pool = [];
          for (var n = 1; n <= 15; n++) {
            pool.push(column * 15 + n);
          }
          return shuffle(below, pool, 5);
        }).then(function (picks) {
          picks.forEach(function (number, row) { cells[row * 5 + column] = number; });
        });
      })(c);
    }
    return chain.then(function () {
      cells[FREE] = 0;
      return cells;
    });
  }

  function countLines(cells, balls) {
    var drawn = { 0: true };
    balls.forEach(function (ball) { drawn[ball] = true; });
    return LINES.filter(function (line) {
      return line.every(function (i) { return drawn[cells[i]]; });
    }).length;
  }

  var verifyInputs = {
    serverSeed: root.querySelector('input[name="verifyServerSeed"]'),
    serverSeedHash: root.querySelector('input[name="verifyServerSeedHash"]'),
    clientSeed: root.querySelector('input[name="verifyClientSeed"]'),
    count: root.querySelector('input[name="verifyCount"]')
  };
  var expected = null; // { balls, lines } as stored, when checking a game from the history

  function verify() {
    casinoFillCode(root);
    var out = field("verifyResult");
    if (!window.crypto || !crypto.subtle) {
      out.textContent = "Проверка в браузере работает только по https";
      return;
    }

    var serverSeed = verifyInputs.serverSeed.value;
    var clientSeed = verifyInputs.clientSeed.value;
    var cardCount = Math.min(4, Math.max(1, parseInt(verifyInputs.count.value, 10) || 1));
    var draws = parseInt(root.getAttribute("data-draws"), 10);
    var expectedHash = verifyInputs.serverSeedHash.value.trim().toLowerCase();

    var cardPromises = [];
    for (var i = 0; i < cardCount; i++) {
      cardPromises.push(computeCard(serverSeed, clientSeed, i));
    }
    Promise.all([casinoSha256Hex(serverSeed), computeBalls(serverSeed, clientSeed, draws), Promise.all(cardPromises)]).then(function (results) {
      var balls = results[1];
      var lineCounts = results[2].map(function (cells) { return countLines(cells, balls); });
      var total = lineCounts.reduce(function (sum, lines) { return sum + multiplier(lines); }, 0);
      var hashOk = results[0] === expectedHash;
      var ballsOk = !expected || balls.join(",") === expected.balls;
      var linesOk = !expected || lineCounts.join(",") === expected.lines;
      out.textContent =
        (hashOk ? "✅ хеш совпал" : "❌ хеш не совпал: " + results[0]) +
        " · шары " + balls.join(" ") + (expected ? (ballsOk ? " ✅" : " ❌") : "") +
        " · линии " + lineCounts.join(" · ") + (expected ? (linesOk ? " ✅" : " ❌") : "") +
        " · выплата ×" + total + " от цены карточки";
      out.className = "roulette-verify-result " + (hashOk && ballsOk && linesOk ? "casino-credit" : "casino-debit");
    });
  }

  root.querySelector('[data-action="verify"]').addEventListener("click", function () {
    expected = null;
    verify();
  });

  field("history").addEventListener("click", function (event) {
    var button = event.target.closest(".bingo-verify-game");
    if (!button) {
      return;
    }
    var row = button.closest("tr");
    verifyInputs.serverSeed.value = row.getAttribute("data-server-seed");
    verifyInputs.serverSeedHash.value = row.getAttribute("data-server-seed-hash");
    verifyInputs.clientSeed.value = row.getAttribute("data-client-seed");
    verifyInputs.count.value = row.getAttribute("data-count");
    expected = { balls: row.getAttribute("data-balls"), lines: row.getAttribute("data-lines") };
    var details = root.querySelector(".roulette-fairness");
    details.open = true;
    details.scrollIntoView({ behavior: "smooth", block: "start" });
    verify();
  });

  // Until the first game, show the latest one.
  var latest = JSON.parse(root.querySelector("[data-bingo-latest]").textContent || "null");
  if (latest) {
    count = latest.count;
    showGame(latest);
    cards.forEach(function (card, index) {
      card.el.classList.toggle("bingo-card-win", multiplier(latest.lines[index].length) > 0);
    });
  } else {
    layout([null]);
  }
  renderControls();
})();

// Binary options: a new fork every 5 s, bets on it, and the viewer's bets
// counting down to their finish. The page asks for the state right after
// each tick; countdowns run on the server's clock.
(function () {
  var root = document.querySelector("[data-options]");
  if (!root) {
    return;
  }
  var page = document.querySelector("[data-crypto]") || document;

  var ROUND_MS = 5000;
  var symbol = root.querySelector("[data-option-symbol]").getAttribute("data-option-symbol");
  var state = null;
  var offset = 0; // server clock − ours
  var busy = false;
  var timer = null;
  var seenSettled = null; // ids of decided bets already shown

  var field = function (name) { return root.querySelector('[data-field="' + name + '"]'); };
  var stakeInput = root.querySelector('input[name="optionStake"]');
  var betButtons = root.querySelectorAll("[data-option-side]");
  var liveSvg = root.querySelector(".options-live-svg");
  var themeStyle = getComputedStyle(document.documentElement);
  var color = function (name, fallback) { return (themeStyle.getPropertyValue(name) || fallback).trim(); };
  var LIVE_W = 760, LIVE_H = 170, LIVE_PAD = { top: 10, right: 10, bottom: 20, left: 88 };
  var LIVE_SPAN_MS = 60000;
  var GROW_MS = 900; // a new tick's segment draws in over this long
  var grow = null; // { from: tick, started: ms } while the newest segment draws in

  // usdText: cents for coins of $100 and more, 1/10 000 below — by the
  // coin's price (reference), which a difference may be far from.
  function usdText(price, reference) {
    var decimals = (reference || price) >= 100 ? 2 : 4;
    var parts = price.toFixed(decimals).split(".");
    return "$" + casinoGroupThousands(parts[0]) + "." + parts[1];
  }

  // focusBet: the running bet on the shown coin that finishes first.
  function focusBet() {
    if (!state) {
      return null;
    }
    for (var i = 0; i < state.open.length; i++) {
      if (state.open[i].symbol === symbol) {
        return state.open[i];
      }
    }
    return null;
  }

  // standing: how the bet stands at price — "win", "inside" or "lose".
  function standing(bet, price) {
    if (bet.isUp ? price > bet.upperUsd : price < bet.lowerUsd) {
      return "win";
    }
    if (price >= bet.lowerUsd && price <= bet.upperUsd) {
      return "inside";
    }
    return "lose";
  }

  // renderLive draws the coin's recent ticks and, with a running bet, its
  // fork, threshold and finish — the newest segment growing in.
  function renderLive() {
    var ticks = (state && state.ticks) || [];
    var box = field("live");
    if (ticks.length < 2) {
      box.hidden = true;
      return;
    }
    box.hidden = false;
    // Drawn at the width it's shown at, so text keeps its size on a phone.
    LIVE_W = Math.round(liveSvg.getBoundingClientRect().width) || 760;
    liveSvg.setAttribute("viewBox", "0 0 " + LIVE_W + " " + LIVE_H);
    var bet = focusBet();
    var t = now();
    var to = Math.max(t, bet ? bet.finish : t) + 2000;
    var from = to - LIVE_SPAN_MS - (bet ? 5000 : 0);

    var points = ticks.filter(function (tick) { return tick.t >= from - 5000; });
    if (points.length < 2) {
      points = ticks.slice(-2);
    }
    // The newest segment grows from the previous tick towards the new one.
    var shown = points.slice();
    if (grow) {
      var progress = Math.min(1, (Date.now() - grow.started) / GROW_MS);
      var last = shown[shown.length - 1];
      var eased = 1 - (1 - progress) * (1 - progress);
      shown[shown.length - 1] = { t: grow.from.t + (last.t - grow.from.t) * eased, price: grow.from.price + (last.price - grow.from.price) * eased };
      if (progress >= 1) {
        grow = null;
      }
    }

    var prices = points.map(function (point) { return point.price; });
    if (bet) {
      prices.push(bet.upperUsd, bet.lowerUsd);
    }
    var min = Math.min.apply(null, prices), max = Math.max.apply(null, prices);
    var pad = (max - min) * 0.15 || max * 0.0005;
    min -= pad;
    max += pad;
    var plotW = LIVE_W - LIVE_PAD.left - LIVE_PAD.right, plotH = LIVE_H - LIVE_PAD.top - LIVE_PAD.bottom;
    var x = function (ms) { return LIVE_PAD.left + (ms - from) / (to - from) * plotW; };
    var y = function (price) { return LIVE_PAD.top + (max - price) / (max - min) * plotH; };

    var success = color("--success", "#39ff8f"), danger = color("--danger", "#ff5c5c"), warn = color("--warn", "#e8c547"), accent = color("--accent", "#39ff8f");
    var parts = [];
    for (var i = 0; i <= 2; i++) {
      var value = min + (max - min) * i / 2;
      parts.push('<line x1="' + LIVE_PAD.left + '" y1="' + y(value) + '" x2="' + (LIVE_W - LIVE_PAD.right) + '" y2="' + y(value) + '" stroke="currentColor" opacity="0.15" />');
      parts.push('<text x="' + (LIVE_PAD.left - 6) + '" y="' + y(value) + '" text-anchor="end" dominant-baseline="middle" font-size="11" fill="currentColor" opacity="0.6">' + usdText(value) + "</text>");
    }
    var newest = shown[shown.length - 1];
    var lineColor = accent;
    if (bet) {
      var bandX = x(Math.max(from, bet.start)), bandEnd = x(bet.finish);
      parts.push('<rect x="' + bandX + '" y="' + y(bet.upperUsd) + '" width="' + Math.max(0, bandEnd - bandX) + '" height="' + Math.max(1, y(bet.lowerUsd) - y(bet.upperUsd)) + '" fill="' + warn + '" opacity="0.15" />');
      var threshold = bet.isUp ? bet.upperUsd : bet.lowerUsd;
      parts.push('<line x1="' + LIVE_PAD.left + '" y1="' + y(threshold) + '" x2="' + (LIVE_W - LIVE_PAD.right) + '" y2="' + y(threshold) + '" stroke="' + warn + '" stroke-dasharray="5,4" />');
      parts.push('<line x1="' + bandEnd + '" y1="' + LIVE_PAD.top + '" x2="' + bandEnd + '" y2="' + (LIVE_H - LIVE_PAD.bottom) + '" stroke="currentColor" opacity="0.5" stroke-dasharray="2,3" />');
      parts.push('<text x="' + bandEnd + '" y="' + (LIVE_H - 5) + '" text-anchor="end" font-size="11" fill="currentColor" opacity="0.7">финиш ' + bet.finishLabel + "</text>");
      // Coloured by the latest tick, as the heading is — not by the
      // point still growing towards it.
      var where = standing(bet, points[points.length - 1].price);
      lineColor = where === "win" ? success : (where === "inside" ? warn : danger);
    }
    parts.push('<polyline points="' + shown.map(function (point) { return x(point.t) + "," + y(point.price); }).join(" ") + '" fill="none" stroke="' + lineColor + '" stroke-width="2.5" stroke-linejoin="round" />');
    parts.push('<circle cx="' + x(newest.t) + '" cy="' + y(newest.price) + '" r="4.5" fill="' + lineColor + '" />');
    liveSvg.innerHTML = parts.join("");

    renderLiveHead(bet, points[points.length - 1].price);
  }

  function renderLiveHead(bet, price) {
    var priceField = field("livePrice"), note = field("liveNote");
    priceField.textContent = symbol + " " + usdText(price);
    if (!bet) {
      priceField.className = "options-live-price";
      note.textContent = "";
      return;
    }
    var left = bet.finish - now();
    var where = standing(bet, price);
    var threshold = bet.isUp ? bet.upperUsd : bet.lowerUsd;
    var gap = usdText(Math.abs(price - threshold), price);
    var text = where === "win" ? "✅ " + (bet.isUp ? "выше" : "ниже") + " порога на " + gap
      : (where === "inside" ? "⏸ внутри вилки, до порога " + gap : "❌ не в ту сторону, до порога " + gap);
    priceField.className = "options-live-price " + (where === "win" ? "casino-credit" : (where === "inside" ? "options-inside" : "casino-debit"));
    note.textContent = text + (left > 0 ? " · финиш через " + seconds(left) + " с" : " · считаем итог…");
  }

  function now() {
    return Date.now() + offset;
  }

  function stake() {
    var value = parseInt(stakeInput.value, 10);
    return value >= 1 ? value : 0;
  }

  function seconds(ms) {
    return Math.max(0, Math.ceil(ms / 1000));
  }

  function renderOffer() {
    var round = state && state.round;
    var open = round && now() < round.closes;
    if (round) {
      field("upper").textContent = round.upper;
      field("lower").textContent = round.lower;
      field("offerHead").textContent = symbol + " сейчас " + round.price + " · где будет в " + round.finishLabel + "? " +
        (open ? "ставки ещё " + seconds(round.closes - now()) + " с" : "новая вилка…");
      field("timerBar").style.width = open ? Math.max(0, (round.closes - now()) / ROUND_MS * 100) + "%" : "0";
    } else {
      field("upper").textContent = "—";
      field("lower").textContent = "—";
      field("offerHead").textContent = "вилка появится через пару секунд…";
      field("timerBar").style.width = "0";
    }
    betButtons.forEach(function (button) {
      button.disabled = busy || !open || stake() === 0;
    });
  }

  function cell(row, text, className) {
    var td = document.createElement("td");
    if (className) {
      td.className = className;
    }
    td.textContent = text;
    row.appendChild(td);
    return td;
  }

  function renderBets() {
    var body = field("optionBets");
    body.textContent = "";
    if (!state) {
      return;
    }
    state.open.forEach(function (bet) {
      var row = document.createElement("tr");
      cell(row, bet.bet, "nowrap");
      cell(row, bet.stake + "💵");
      cell(row, bet.startPrice);
      cell(row, bet.finishLabel);
      var left = bet.finish - now();
      cell(row, left > 0 ? "⏳ " + seconds(left) + " с" : "считаем…", "options-running");
      body.appendChild(row);
    });
    state.settled.forEach(function (bet) {
      var row = document.createElement("tr");
      cell(row, bet.bet, "nowrap");
      cell(row, bet.stake + "💵");
      cell(row, bet.startPrice);
      cell(row, bet.finishLabel + (bet.finishPrice ? " · " + bet.finishPrice : ""), "nowrap");
      cell(row, bet.status === "возврат" ? "возврат" : bet.net + "💵", bet.isWin ? "casino-credit" : "casino-debit");
      body.appendChild(row);
    });
    field("noBets").hidden = state.open.length + state.settled.length > 0;
  }

  // apply takes a fresh state: the balance flashes for a bet that has
  // just been decided since the last one.
  function apply(json) {
    offset = json.now - Date.now();
    var flash = null;
    var ids = {};
    json.settled.forEach(function (bet) {
      ids[bet.id] = true;
      if (seenSettled && !seenSettled[bet.id]) {
        flash = bet.isWin ? "win" : (flash || "loss");
      }
    });
    var hadOpen = state && state.open.length > 0;
    var previousTicks = state && state.ticks;
    seenSettled = ids;
    if (previousTicks && previousTicks.length && json.ticks.length && json.ticks[json.ticks.length - 1].t > previousTicks[previousTicks.length - 1].t) {
      grow = { from: previousTicks[previousTicks.length - 1], started: Date.now() };
    }
    state = json;
    casinoShowBalance(page, json.balanceRaw, flash);
    document.dispatchEvent(new CustomEvent("casino-balance", { detail: json.balanceRaw }));
    if (flash || (hadOpen && json.open.length === 0)) {
      document.dispatchEvent(new CustomEvent("casino-crypto-trade", { detail: symbol }));
    }
    renderOffer();
    renderBets();
    renderLive();
  }

  // load asks for the state, then again right after the next tick — or
  // in a second, while the coin's first round is still on its way.
  function load() {
    clearTimeout(timer);
    fetch(root.getAttribute("data-state-url") + "?symbol=" + encodeURIComponent(symbol), { credentials: "same-origin" })
      .then(function (response) { return response.json(); })
      .then(function (json) {
        if (!json.error) {
          apply(json);
        }
      })
      .catch(function () {})
      .then(function () {
        var wait = 1000;
        if (state && state.round && state.round.closes > now()) {
          wait = state.round.closes - now() + 400;
        }
        timer = setTimeout(load, document.hidden ? Math.max(wait, ROUND_MS) : wait);
      });
  }

  betButtons.forEach(function (button) {
    button.addEventListener("click", function () {
      var round = state && state.round;
      if (busy || !round || stake() === 0) {
        return;
      }
      busy = true;
      renderOffer();
      fetch(root.getAttribute("data-bet-url"), {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ requestId: casinoRandomClientSeed(), symbol: symbol, side: button.getAttribute("data-option-side"), stake: stake(), round: round.start })
      })
        .then(function (response) { return response.json(); })
        .then(function (json) {
          if (json.error) {
            if (json.round) {
              state.round = json.round;
            }
            throw new Error(json.error);
          }
          state.open.push(json.bet);
          state.open.sort(function (a, b) { return a.finish - b.finish; });
          renderLive();
          casinoShowBalance(page, json.balanceRaw);
          document.dispatchEvent(new CustomEvent("casino-balance", { detail: json.balanceRaw }));
          document.dispatchEvent(new CustomEvent("casino-crypto-trade", { detail: symbol }));
          renderBets();
        })
        .catch(function (error) {
          showErrorPopup(error && error.message ? error.message : "Не удалось сделать ставку");
        })
        .then(function () {
          busy = false;
          renderOffer();
        });
    });
  });

  root.querySelectorAll("[data-option-symbol]").forEach(function (button) {
    button.addEventListener("click", function () {
      symbol = button.getAttribute("data-option-symbol");
      root.querySelectorAll("[data-option-symbol]").forEach(function (other) {
        other.classList.toggle("selected", other === button);
      });
      if (state) {
        state.round = null;
      }
      renderOffer();
      load();
    });
  });

  stakeInput.addEventListener("input", renderOffer);
  setInterval(function () {
    renderOffer();
    if (state && state.open.length) {
      renderBets();
    }
    if (!grow) {
      renderLive();
    }
  }, 250);
  // While the newest segment grows in, redraw at the frame rate.
  (function frame() {
    if (grow) {
      renderLive();
    }
    (window.requestAnimationFrame || function (f) { setTimeout(f, 40); })(frame);
  })();
  document.addEventListener("visibilitychange", function () {
    if (!document.hidden) {
      load();
    }
  });

  load();
})();
