const app = require('express')();
app.get('/health', (req, res) => res.send('ok'));
app.use('/api', require('./routes/users'));
app.listen(3000);
