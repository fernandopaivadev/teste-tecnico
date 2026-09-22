(function () {
  var travelId = window.__TRAVEL_ID__;
  var selected = null;

  var seats = document.querySelectorAll('.seat');
  var btnReserve = document.getElementById('btn-reserve');
  var selection = document.getElementById('selection');
  var message = document.getElementById('message');

  seats.forEach(function (seat) {
    seat.addEventListener('click', function () {
      seats.forEach(function (s) { s.classList.remove('selected'); });
      selected = {
        id: seat.dataset.seatId,
        number: seat.dataset.seatNumber
      };
      seat.classList.add('selected');
      selection.textContent = 'Poltrona ' + selected.number + ' selecionada';
      btnReserve.disabled = false;
      message.textContent = '';
    });
  });

  btnReserve.addEventListener('click', function () {
    if (!selected) return;
    btnReserve.disabled = true;

    fetch('/api/reservations', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ travel_id: Number(travelId), seat_id: Number(selected.id) })
    })
      .then(function (resp) {
        if (!resp.ok) {
          return resp.json().then(function (body) {
            throw new Error(body.error || 'Erro ao reservar');
          });
        }
        return resp.json();
      })
      .then(function (data) {
        window.location.href = '/reserva/' + data.reservation.code;
      })
      .catch(function (err) {
        message.textContent = err.message;
        btnReserve.disabled = false;
      });
  });
})();