/* Fee Installment & Retention Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of a threshold, an allocation rule or a rounding rule to drift out of step
 * with the one that is tested.
 *
 * Money arrives as integer minor units and is formatted here with integer
 * arithmetic only — no division into a float anywhere, not even for display.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a student's name or a note is whatever somebody typed, and it goes into the
 * page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* ---------- state the page keeps ---------- */

  var state = null;    // the last /api/state payload
  var board = null;    // the last /api/board payload
  var current = null;  // the last /api/student payload
  var pendingPlan = null; // installments worked out but not yet appended

  function asOf() { return byId("asof").value || ""; }
  function chosenStudent() { return byId("student-pick").value || ""; }
  function symbol() { return state && state.params ? state.params.currency.symbol : ""; }

  // money formats integer minor units for display. The split is done with
  // integer arithmetic so no amount ever becomes a float, not even on its way
  // to the screen.
  function money(minor) {
    var units = Number(minor) || 0;
    var sign = units < 0 ? "-" : "";
    if (units < 0) units = -units;
    var major = Math.floor(units / 100);
    var rest = units % 100;
    return sign + symbol() + major.toLocaleString("en-IN") + "." + (rest < 10 ? "0" : "") + rest;
  }

  function chip(text, tone) {
    return el("span", "chip " + (tone || "grey"), text);
  }

  function toneForStatus(status) {
    if (status === "fired") return "red";
    if (status === "no-data") return "amber";
    return "green";
  }

  /* ---------- tabs ---------- */

  var tabs = ["board", "student", "record", "remind", "settings"];

  function showTab(name) {
    tabs.forEach(function (tab) {
      byId("panel-" + tab).hidden = tab !== name;
    });
    Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
  }

  Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });

  /* ---------- the review board ---------- */

  function countCard(n, label, tone) {
    var card = el("div", "c " + (tone || "grey"));
    card.appendChild(el("div", "n", n));
    card.appendChild(el("div", "l", label));
    return card;
  }

  function drawBoard() {
    var counts = byId("board-counts");
    var body = byId("board-table").tBodies[0];
    clear(counts);
    clear(body);
    if (!board) return;

    counts.appendChild(countCard(board.rows.length, "students", "grey"));
    counts.appendChild(countCard(board.flagged, "flagged", board.flagged ? "red" : "grey"));
    counts.appendChild(countCard(board.incomplete, "not fully assessed", board.incomplete ? "amber" : "green"));
    counts.appendChild(countCard(money(board.overdue), "overdue in all", board.overdue ? "red" : "green"));
    counts.appendChild(countCard(board.withdrawn, "withdrawn", "grey"));

    byId("board-empty").hidden = board.rows.length > 0;
    byId("board-table").hidden = board.rows.length === 0;

    board.rows.forEach(function (row) {
      var tr = el("tr");
      if (row.assessment.flagged) tr.className = "gone";

      var flagCell = el("td");
      if (row.assessment.flagged) {
        flagCell.appendChild(chip(row.assessment.fired + " of 3", "red"));
      } else if (!row.assessment.complete) {
        flagCell.appendChild(chip("incomplete", "amber"));
      } else {
        flagCell.appendChild(chip("nothing fired", "green"));
      }
      tr.appendChild(flagCell);

      var who = el("td");
      who.appendChild(el("strong", null, row.student.name));
      var sub = el("span", "sub2", [row.student.course, row.student.batch].filter(Boolean).join(" · "));
      who.appendChild(sub);
      if (row.fee.withdrawn) who.appendChild(el("span", "sub2", "withdrew " + row.fee.withdrawnOn));
      tr.appendChild(who);

      var signals = el("td");
      row.assessment.signals.forEach(function (signal) {
        if (signal.status === "clear") return;
        var line = el("span", "sub2", signal.name + ": " + signal.observed);
        signals.appendChild(line);
      });
      if (!signals.firstChild) signals.appendChild(el("span", "sub2", "nothing fired, nothing missing"));
      tr.appendChild(signals);

      tr.appendChild(el("td", "num", row.fee.hasPlan ? money(row.fee.outstanding) : "no plan"));
      tr.appendChild(el("td", "num", row.fee.overdueCount ? row.fee.overdueCount + " · " + money(row.fee.overdueAmount) : "—"));
      tr.appendChild(el("td", "mono", row.lastContact || "—"));

      var acts = el("td", "acts");
      var open = el("button", null, "Open");
      open.addEventListener("click", function () {
        byId("student-pick").value = row.student.id;
        loadStudent().then(function () { showTab("student"); });
      });
      acts.appendChild(open);
      tr.appendChild(acts);

      body.appendChild(tr);
    });

    var note = byId("board-note");
    clear(note);
    note.appendChild(el("p", null, board.disclaimer));
    note.appendChild(el("p", null,
      "Worst first, and a student whose assessment is incomplete ranks above one with nothing fired — " +
      "because nobody has measured them, not because they are doing well."));
  }

  /* ---------- one student ---------- */

  function drawAssessment(assessment) {
    var host = byId("assessment");
    clear(host);

    var tone = assessment.flagged ? "flagged" : (assessment.complete ? "quiet" : "incomplete");
    var verdict = el("div", "verdict " + tone);
    verdict.appendChild(el("div", "k", "As of " + assessment.asOf));
    verdict.appendChild(el("div", "v", assessment.headline));
    verdict.appendChild(el("div", "sub",
      "This centre flags a student when " + assessment.flagAtSignals + " of the 3 signals fire. " +
      "Change that, and every threshold under it, on the Thresholds tab."));
    verdict.appendChild(el("p", "disclaimer", assessment.disclaimer));
    host.appendChild(verdict);

    if (assessment.missing && assessment.missing.length) {
      var missing = el("div", "missing");
      missing.appendChild(el("strong", null, "What could not be measured"));
      var list = el("ul");
      assessment.missing.forEach(function (line) { list.appendChild(el("li", null, line)); });
      missing.appendChild(list);
      host.appendChild(missing);
    }

    assessment.signals.forEach(function (signal) {
      var card = el("div", "signal " + signal.status);
      var head = el("div", "head");
      head.appendChild(el("span", "name", signal.name));
      head.appendChild(chip(signal.status === "no-data" ? "no data" : signal.status, toneForStatus(signal.status)));
      card.appendChild(head);
      card.appendChild(el("p", "observed", signal.observed));
      card.appendChild(el("p", "rule", "Rule: " + signal.threshold + " · window: " + signal.window +
        " · the setting that changes this is “" + signal.param + "”"));
      if (signal.detail && signal.detail.length) {
        var detail = el("ul", "detail");
        signal.detail.forEach(function (line) { detail.appendChild(el("li", null, line)); });
        card.appendChild(detail);
      }
      host.appendChild(card);
    });
  }

  function drawPlan(fee) {
    var body = byId("plan-table").tBodies[0];
    var empty = byId("plan-empty");
    clear(body);

    if (!fee.hasPlan) {
      byId("plan-table").hidden = true;
      empty.hidden = false;
      empty.textContent = fee.planRevisions
        ? "A fee plan exists but none of its revisions had taken effect by this date, so nothing is owed yet on this date."
        : "No fee plan has been recorded for this student. Until one is, this tool knows nothing about what they owe — which is not the same as owing nothing.";
      clear(byId("fee-counts"));
      return;
    }
    byId("plan-table").hidden = false;
    empty.hidden = true;

    fee.installments.forEach(function (inst) {
      var tr = el("tr");
      if (inst.overdue) tr.className = "gone";
      if (inst.timing === "cancelled") tr.className = "struck";
      tr.appendChild(el("td", "num", inst.index));
      tr.appendChild(el("td", null, inst.label || ("Installment " + inst.index)));
      var due = el("td", "mono", inst.dueOn);
      if (inst.daysOverdue) due.appendChild(el("span", "sub2", inst.daysOverdue + " days late"));
      tr.appendChild(due);
      tr.appendChild(el("td", "num", money(inst.amount)));
      tr.appendChild(el("td", "num", money(inst.allocated)));
      tr.appendChild(el("td", "num", money(inst.shortfall)));
      var stateCell = el("td");
      var tone = inst.timing === "cancelled" ? "grey"
        : inst.overdue ? "red"
          : inst.settled === "paid" ? "green"
            : inst.timing === "upcoming" ? "grey" : "amber";
      // A settled installment is paid, whatever its date did; only an open
      // one is described by its timing as well.
      stateCell.appendChild(chip(inst.settled === "paid" ? "paid" : inst.settled + " · " + inst.timing, tone));
      tr.appendChild(stateCell);
      body.appendChild(tr);
    });

    var counts = byId("fee-counts");
    clear(counts);
    counts.appendChild(countCard(money(fee.scheduled), "whole schedule", "grey"));
    counts.appendChild(countCard(money(fee.billed), "fallen due", "grey"));
    counts.appendChild(countCard(money(fee.netReceived), "received, net of refunds", "green"));
    counts.appendChild(countCard(money(fee.outstanding), "outstanding", fee.outstanding ? "red" : "green"));
    if (fee.credit) counts.appendChild(countCard(money(fee.credit), "paid in advance", "green"));
    if (fee.cancelledCount) counts.appendChild(countCard(money(fee.cancelledAmount), "cancelled on withdrawal", "grey"));
  }

  var kindWords = {
    "plan": "fee plan",
    "receipt": "receipt",
    "refund": "refund",
    "attendance": "attendance",
    "test": "test score",
    "withdrawal": "withdrawal",
    "reminder": "reminder prepared",
    "reminder-sent": "marked sent by you"
  };

  function entryDetail(entry) {
    switch (entry.kind) {
      case "plan":
        return (entry.installments || []).map(function (inst) {
          return (inst.label || "installment") + " due " + inst.dueOn + " " + money(inst.amount);
        }).join(" · ");
      case "attendance":
        return entry.attended + " of " + entry.sessions + " sessions attended";
      case "test":
        return entry.testName + ": " + entry.score + " out of " + entry.maxScore;
      case "receipt":
        return [entry.method, entry.receiptNo ? "receipt no. " + entry.receiptNo : ""].filter(Boolean).join(" · ");
      case "reminder":
        return "prepared for " + entry.channel + (entry.note ? " · " + entry.note : "");
      case "reminder-sent":
        return "you marked a prepared message as sent";
      default:
        return "";
    }
  }

  function drawLedger(student) {
    var body = byId("ledger-table").tBodies[0];
    clear(body);
    byId("ledger-empty").hidden = student.entries.length > 0;
    byId("ledger-table").hidden = student.entries.length === 0;

    student.entries.forEach(function (entry) {
      var tr = el("tr");
      if (entry.superseded) tr.className = "struck";
      tr.appendChild(el("td", "num", entry.seq));
      var kind = el("td", "kind", kindWords[entry.kind] || entry.kind);
      if (entry.supersedes) kind.appendChild(el("span", "sub2", "corrects an earlier entry"));
      if (entry.superseded) kind.appendChild(el("span", "sub2", "superseded by a later correction"));
      tr.appendChild(kind);
      tr.appendChild(el("td", "mono", entry.onDate));
      tr.appendChild(el("td", "mono", (entry.recordedAt || "").replace("T", " ").replace("Z", " UTC")));
      var detail = el("td", null, entryDetail(entry));
      if (entry.note) detail.appendChild(el("span", "sub2", entry.note));
      if (entry.kind === "reminder" && student.sentMarks[entry.id]) {
        detail.appendChild(el("span", "sub2", "you marked this sent on " + student.sentMarks[entry.id]));
      } else if (entry.kind === "reminder") {
        detail.appendChild(el("span", "sub2", "prepared only — not sent"));
      }
      tr.appendChild(detail);
      tr.appendChild(el("td", "num", entry.amount ? money(entry.amount) : ""));

      var acts = el("td", "acts");
      if (entry.kind === "reminder" && !student.sentMarks[entry.id]) {
        var mark = el("button", null, "I sent it");
        mark.addEventListener("click", function () {
          appendEntry({
            studentId: student.student.id, kind: "reminder-sent",
            onDate: state.today, about: entry.id
          }, "Marked as sent — your word, recorded as yours.");
        });
        acts.appendChild(mark);
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    // The correction picker only offers rows that can still be corrected.
    var picker = byId("cx-entry");
    clear(picker);
    var none = el("option", null, "— choose an entry —");
    none.value = "";
    picker.appendChild(none);
    student.entries.forEach(function (entry) {
      if (entry.superseded) return;
      if (entry.kind === "reminder" || entry.kind === "reminder-sent") return;
      var option = el("option", null,
        "#" + entry.seq + " " + (kindWords[entry.kind] || entry.kind) + " on " + entry.onDate +
        (entry.amount ? " · " + money(entry.amount) : ""));
      option.value = entry.id;
      option.setAttribute("data-kind", entry.kind);
      picker.appendChild(option);
    });
  }

  function loadStudent() {
    var id = chosenStudent();
    if (!id) {
      current = null;
      byId("student-name").textContent = "No student chosen";
      byId("student-sub").textContent = "Add a student under Record something, or pick one above.";
      clear(byId("assessment"));
      return Promise.resolve();
    }
    return api("GET", "/api/student" + query({ id: id, asOf: asOf() })).then(function (payload) {
      current = payload;
      byId("student-name").textContent = payload.student.name;
      byId("student-sub").textContent = [
        payload.student.course, payload.student.batch,
        payload.student.enrolledOn ? "enrolled " + payload.student.enrolledOn : "",
        payload.student.guardianPhone ? "guardian " + payload.student.guardianPhone : "",
        payload.student.phone ? "student " + payload.student.phone : ""
      ].filter(Boolean).join(" · ");
      byId("record-for").textContent = "A fee plan for " + payload.student.name;
      byId("rounding-note").textContent = payload.roundingRule;
      drawAssessment(payload.assessment);
      drawPlan(payload.fee);
      drawLedger(payload);
    }).catch(fail);
  }

  /* ---------- appending ---------- */

  function needStudent() {
    if (!chosenStudent()) {
      flash("Choose a student first — the picker is at the top of the page.", "bad");
      return false;
    }
    return true;
  }

  function appendEntry(body, okMessage) {
    return api("POST", "/api/entry", body).then(function () {
      flash(okMessage, "ok");
      return refresh();
    }).catch(fail);
  }

  byId("add-student").addEventListener("click", function () {
    api("POST", "/api/student", {
      name: byId("new-name").value,
      course: byId("new-course").value,
      batch: byId("new-batch").value,
      phone: byId("new-phone").value,
      guardianPhone: byId("new-guardian").value,
      enrolledOn: byId("new-enrolled").value || ""
    }).then(function (saved) {
      flash("Added " + saved.name + ". Give them a fee plan next.", "ok");
      ["new-name", "new-course", "new-batch", "new-phone", "new-guardian"].forEach(function (id) { byId(id).value = ""; });
      return refresh(saved.id);
    }).catch(fail);
  });

  byId("plan-preview").addEventListener("click", function () {
    api("GET", "/api/plan-preview" + query({
      total: byId("plan-total").value,
      count: byId("plan-count").value,
      firstDueOn: byId("plan-first").value,
      everyMonths: byId("plan-every").value
    })).then(function (preview) {
      pendingPlan = preview.installments;
      var host = byId("plan-preview-out");
      clear(host);
      var table = el("table", "breakdown");
      var head = el("tr");
      ["Installment", "Due", "Amount"].forEach(function (h) { head.appendChild(el("th", null, h)); });
      table.appendChild(head);
      preview.installments.forEach(function (inst) {
        var tr = el("tr");
        tr.appendChild(el("td", null, inst.label));
        tr.appendChild(el("td", "num", inst.dueOn));
        tr.appendChild(el("td", "num", money(inst.amount)));
        table.appendChild(tr);
      });
      var total = el("tr", "total");
      total.appendChild(el("td", null, "Total"));
      total.appendChild(el("td", null, ""));
      total.appendChild(el("td", "num", money(preview.total)));
      table.appendChild(total);
      host.appendChild(table);
      host.appendChild(el("p", "note", preview.roundingRule));
      byId("plan-save").disabled = false;
      flash("", null);
    }).catch(function (err) { pendingPlan = null; byId("plan-save").disabled = true; fail(err); });
  });

  byId("plan-save").addEventListener("click", function () {
    if (!needStudent()) return;
    if (!pendingPlan) { flash("Work out the installments first.", "bad"); return; }
    appendEntry({
      studentId: chosenStudent(), kind: "plan",
      onDate: byId("plan-effective").value || state.today,
      installments: pendingPlan
    }, "Fee plan appended. The schedule in force is replayed from it.").then(function () {
      pendingPlan = null;
      byId("plan-save").disabled = true;
      clear(byId("plan-preview-out"));
    });
  });

  byId("add-receipt").addEventListener("click", function () {
    if (!needStudent()) return;
    appendEntry({
      studentId: chosenStudent(), kind: "receipt",
      onDate: byId("rc-date").value || state.today,
      amount: toMinor(byId("rc-amount").value),
      method: byId("rc-method").value,
      receiptNo: byId("rc-no").value,
      note: byId("rc-note").value
    }, "Receipt appended. Every balance on this page was just replayed from the ledger.").then(function () {
      byId("rc-amount").value = "";
      byId("rc-no").value = "";
      byId("rc-note").value = "";
    });
  });

  byId("add-attendance").addEventListener("click", function () {
    if (!needStudent()) return;
    appendEntry({
      studentId: chosenStudent(), kind: "attendance",
      onDate: byId("at-date").value || state.today,
      sessions: Number(byId("at-sessions").value),
      attended: Number(byId("at-attended").value)
    }, "Attendance appended.");
  });

  byId("add-test").addEventListener("click", function () {
    if (!needStudent()) return;
    appendEntry({
      studentId: chosenStudent(), kind: "test",
      onDate: byId("ts-date").value || state.today,
      testName: byId("ts-name").value,
      score: Number(byId("ts-score").value),
      maxScore: Number(byId("ts-max").value)
    }, "Test score appended.");
  });

  byId("add-withdrawal").addEventListener("click", function () {
    if (!needStudent()) return;
    appendEntry({
      studentId: chosenStudent(), kind: "withdrawal",
      onDate: byId("wd-date").value || state.today,
      note: byId("wd-note").value
    }, "Withdrawal appended. Installments falling due after that date are no longer counted as owed.");
  });

  byId("add-refund").addEventListener("click", function () {
    if (!needStudent()) return;
    appendEntry({
      studentId: chosenStudent(), kind: "refund",
      onDate: byId("wd-date").value || state.today,
      amount: toMinor(byId("wd-amount").value),
      note: byId("wd-note").value
    }, "Refund appended.");
  });

  byId("add-correction").addEventListener("click", function () {
    if (!needStudent()) return;
    var picker = byId("cx-entry");
    var id = picker.value;
    if (!id) { flash("Choose the entry that is wrong.", "bad"); return; }
    var kind = picker.options[picker.selectedIndex].getAttribute("data-kind");
    var body = {
      studentId: chosenStudent(), kind: kind, supersedes: id,
      onDate: byId("cx-date").value || state.today,
      note: byId("cx-note").value
    };
    if (kind === "receipt" || kind === "refund") {
      body.amount = toMinor(byId("cx-amount").value);
    }
    if (kind === "attendance" || kind === "test") {
      var parts = String(byId("cx-extra").value).split("/");
      if (parts.length !== 2) { flash("Give the corrected figures as 7/10.", "bad"); return; }
      if (kind === "attendance") {
        body.attended = Number(parts[0]);
        body.sessions = Number(parts[1]);
      } else {
        body.score = Number(parts[0]);
        body.maxScore = Number(parts[1]);
        body.testName = "corrected";
      }
    }
    if (kind === "plan") {
      if (!pendingPlan) { flash("Work out the corrected installments under “A fee plan” first.", "bad"); return; }
      body.installments = pendingPlan;
    }
    appendEntry(body, "Correction appended. Both rows stay in the ledger.").then(function () {
      byId("cx-note").value = "";
      byId("cx-amount").value = "";
      byId("cx-extra").value = "";
    });
  });

  // toMinor sends the typed amount to the server as a string so that the one
  // tested parser decides what it means. An empty box is nought.
  function toMinor(raw) {
    var text = String(raw || "").trim();
    return text === "" ? 0 : text;
  }

  /* ---------- reminders ---------- */

  byId("rm-draft").addEventListener("click", function () {
    if (!needStudent()) return;
    drawPrepared(null);
  });

  function drawPrepared(overrideText) {
    api("GET", "/api/reminder" + query({
      student: chosenStudent(),
      template: byId("rm-template").value,
      channel: byId("rm-channel").value,
      to: byId("rm-to").value,
      text: overrideText || "",
      asOf: asOf()
    })).then(function (prepared) {
      var host = byId("rm-out");
      clear(host);

      var panel = el("div", "prepared");
      var head = el("h3", null, "Prepared, not sent ");
      head.appendChild(el("span", "status", prepared.status));
      panel.appendChild(head);
      panel.appendChild(el("p", "to",
        "to the " + prepared.to.whom + (prepared.to.number ? ": " + prepared.to.number : ": no number on file")));

      var box = el("textarea");
      box.value = prepared.text;
      box.setAttribute("aria-label", "The message, yours to edit before you send it");
      panel.appendChild(box);

      var row = el("div", "btnrow");
      var rebuild = el("button", "btn", "Rebuild the link from my words");
      rebuild.addEventListener("click", function () { drawPrepared(box.value); });
      row.appendChild(rebuild);

      if (prepared.link) {
        var open = el("a", "btn", prepared.channel === "sms" ? "Open my messaging app" : "Open WhatsApp");
        open.href = prepared.link;
        open.target = "_blank";
        open.rel = "noopener noreferrer";
        row.appendChild(open);
      }
      var record = el("button", "btn", "Record that I prepared this");
      record.addEventListener("click", function () {
        appendEntry({
          studentId: chosenStudent(), kind: "reminder", onDate: state.today,
          channel: byId("rm-channel").value, note: byId("rm-template").value
        }, "Recorded as prepared. It is not marked sent until you say you sent it.");
      });
      row.appendChild(record);
      panel.appendChild(row);

      if (prepared.link) {
        var linkbox = el("div", "linkbox");
        linkbox.appendChild(document.createTextNode("The link this opens: "));
        var shown = el("a", null, prepared.link);
        shown.href = prepared.link;
        shown.target = "_blank";
        shown.rel = "noopener noreferrer";
        linkbox.appendChild(shown);
        panel.appendChild(linkbox);
      }

      if (prepared.problems && prepared.problems.length) {
        var problems = el("ul", "problems");
        prepared.problems.forEach(function (line) { problems.appendChild(el("li", null, line)); });
        panel.appendChild(problems);
      }
      panel.appendChild(el("p", "sentlog", prepared.notice));
      host.appendChild(panel);
      flash("", null);
    }).catch(fail);
  }

  /* ---------- settings ---------- */

  function fillSettings() {
    var p = state.params;
    byId("st-centre").value = p.centreName || "";
    byId("st-cc").value = p.countryCode || "";
    byId("st-grace").value = p.graceDays;
    byId("st-overdue").value = p.overdueInstallments;
    byId("st-window").value = p.attendanceWindowDays;
    byId("st-floor").value = p.attendanceFloorPct;
    byId("st-tests").value = p.testsPerSide;
    byId("st-drop").value = p.testDropPct;
    byId("st-flagat").value = p.flagAtSignals;

    var currency = byId("st-currency");
    clear(currency);
    state.currencies.forEach(function (c) {
      var option = el("option", null, c.code + " · " + c.symbol + " · " + c.minor);
      option.value = c.code;
      if (c.code === p.currency.code) option.selected = true;
      currency.appendChild(option);
    });

    var bases = byId("bases");
    clear(bases);
    state.bases.forEach(function (basis) {
      var row = el("div", "basis-row");
      row.appendChild(el("div", "name2", basis.label));
      row.appendChild(el("p", "where2", basis.where));
      bases.appendChild(row);
    });

    byId("rounding-full").textContent = state.roundingRule;
    byId("no-statute").textContent =
      "No law sets any figure on this page. Every threshold below is this centre's own policy, " +
      "and none of them has been checked against real dropout outcomes — not this centre's, not anybody's. " +
      "Change them to match how your centre actually works, and read the flags as prompts to talk to somebody.";
    byId("never-sends").textContent = state.neverSends;
    byId("data-file").textContent = state.dataFile.split("/").pop();
    byId("data-file-full").textContent = state.dataFile;
    byId("plan-total-unit").textContent = "in " + p.currency.code + ", e.g. 24500 or 24500.50";
  }

  function paramsFromForm() {
    return {
      centreName: byId("st-centre").value,
      currency: { code: byId("st-currency").value, symbol: "", minor: "" },
      countryCode: byId("st-cc").value,
      graceDays: Number(byId("st-grace").value),
      overdueInstallments: Number(byId("st-overdue").value),
      attendanceWindowDays: Number(byId("st-window").value),
      attendanceFloorPct: Number(byId("st-floor").value),
      testsPerSide: Number(byId("st-tests").value),
      testDropPct: Number(byId("st-drop").value),
      flagAtSignals: Number(byId("st-flagat").value)
    };
  }

  byId("save-params").addEventListener("click", function () {
    api("PUT", "/api/params", paramsFromForm()).then(function (fresh) {
      state = fresh;
      fillSettings();
      flash("Thresholds saved. Every student on the board was just re-measured against them.", "ok");
      return refresh();
    }).catch(fail);
  });

  byId("reset-params").addEventListener("click", function () {
    var defaults = JSON.parse(JSON.stringify(state.defaults));
    defaults.centreName = byId("st-centre").value;
    api("PUT", "/api/params", defaults).then(function (fresh) {
      state = fresh;
      fillSettings();
      flash("Back to this tool's own starting thresholds.", "ok");
      return refresh();
    }).catch(fail);
  });

  /* ---------- wiring ---------- */

  function fillStudentPicker(selectID) {
    var picker = byId("student-pick");
    var keep = selectID || picker.value;
    clear(picker);
    var none = el("option", null, state.students.length ? "— choose a student —" : "— no students yet —");
    none.value = "";
    picker.appendChild(none);
    state.students.forEach(function (student) {
      var option = el("option", null, student.name + (student.course ? " · " + student.course : ""));
      option.value = student.id;
      if (student.id === keep) option.selected = true;
      picker.appendChild(option);
    });
  }

  function refresh(selectID) {
    return api("GET", "/api/state").then(function (fresh) {
      state = fresh;
      fillSettings();
      fillStudentPicker(selectID);

      var templates = byId("rm-template");
      if (!templates.firstChild) {
        state.templates.forEach(function (template) {
          var option = el("option", null, template.name + " — " + template.purpose);
          option.value = template.key;
          templates.appendChild(option);
        });
      }
      if (!byId("asof").value) byId("asof").value = state.today;

      var link = query({ asOf: asOf() });
      byId("dl-review").href = "/api/review.csv" + link;

      return api("GET", "/api/board" + link);
    }).then(function (fresh) {
      board = fresh;
      drawBoard();
      return loadStudent();
    }).catch(fail);
  }

  byId("asof").addEventListener("change", function () { refresh(); });
  byId("student-pick").addEventListener("change", function () { loadStudent(); });

  refresh();

  /* ---------- theme toggle (same behaviour as the explainer site) ---------- */

  (function () {
    var root = document.documentElement;
    function stored() { try { return localStorage.getItem("omsme-theme"); } catch (e) { return null; } }
    function currentTheme() {
      var t = root.getAttribute("data-theme");
      if (t) return t;
      return (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) ? "dark" : "light";
    }
    function paint(button) {
      if (!button) return;
      var dark = currentTheme() === "dark";
      button.textContent = dark ? "☀ Light" : "☾ Dark";
      button.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
    }
    var themer = document.querySelector("[data-themer]");
    if (!themer) return;
    paint(themer);
    themer.addEventListener("click", function () {
      var next = currentTheme() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("omsme-theme", next); } catch (e) { /* private mode */ }
      paint(themer);
    });
    if (window.matchMedia) {
      window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", function () {
        if (!stored()) paint(themer);
      });
    }
  }());
})();
