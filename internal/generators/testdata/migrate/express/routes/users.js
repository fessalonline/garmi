const express = require('express');
const router = express.Router();

router.get('/users', listUsers);
router.get('/users/:id', (req, res) => res.json({ id: req.params.id }));
router.post("/users", createUser);
router.delete('/users/:id/sessions/:sid', revoke);

module.exports = router;
