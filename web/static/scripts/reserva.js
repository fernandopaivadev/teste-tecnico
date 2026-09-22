(function () {
  var res = window.__RESERVATION__;
  var statusEl = document.getElementById('status');
  var countdownEl = document.getElementById('countdown');
  var btnPay = document.getElementById('btn-pay');
  var message = document.getElementById('message');
  var expiresAt = res.expiresAt ? new Date(res.expiresAt.replace(/(\d{2})\/(\d{2})\/(\d{4}) (\d{2}):(\d{2})/, '$3-$2-$1T$4:$5')) : null;

  var statusLabels = {
    pending: 'pendente de pagamento',
    confirmed: 'confirmada',
    expired: 'expirada'
  };

  function setStatus(status) {
    statusEl.textContent = statusLabels[status] || status;
    statusEl.className = 'status status-' + status;
  }

  function updateCountdown() {
    if (!expiresAt || res.status !== 'pending') return;
    var diff = expiresAt.getTime() - Date.now();
    if (diff <= 0) {
      countdownEl.textContent = 'Tempo esgotado. Favor refazer a reserva.';
      return;
    }
    var m = Math.floor(diff / 60000);
    var s = Math.floor((diff % 60000) / 1000);
    countdownEl.textContent = 'Esta reserva expira em ' + m + 'min ' + s + 's';
  }

  function refresh() {
    fetch('/api/reservations/' + res.code)
      .then(function (resp) { return resp.json(); })
      .then(function (data) {
        var status = data.reservation.status;
        if (status !== res.status) {
          res.status = status;
          setStatus(status);
          if (status === 'confirmed') {
            countdownEl.textContent = 'Pagamento confirmado. Poltrona garantida!';
            btnPay.disabled = true;
          } else if (status === 'expired') {
            countdownEl.textContent = 'Reserva expirada. A poltrona foi liberada.';
            btnPay.disabled = true;
          }
        }
      })
      .catch(function () {});
  }

  setStatus(res.status);

  if (btnPay) {
    btnPay.addEventListener('click', function () {
      btnPay.disabled = true;
      var eventId = 'evt_' + Date.now() + '_' + Math.random().toString(36).slice(2, 8);
      fetch('/webhooks/pagamento', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          event_id: eventId,
          reserva_id: res.code,
          payment_id: 'pay_' + eventId,
          status: 'approved'
        })
      })
        .then(function (resp) { return resp.json(); })
        .then(function (data) {
          message.textContent = 'Pagamento enviado: ' + data.result;
          btnPay.disabled = true;
          refresh();
        })
        .catch(function () {
          btnPay.disabled = false;
        });
    });
  }

  updateCountdown();
  setInterval(updateCountdown, 1000);
  setInterval(refresh, 3000);
})();